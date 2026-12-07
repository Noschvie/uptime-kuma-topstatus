import assert from 'node:assert/strict';
import test from 'node:test';
import axios from 'axios';
import { PfsenseMonitor } from '../backend/src/services/pfsenseCollector.js';

const system = { code: 200, response_id: 'SUCCESS', data: { temp_c: 40 } };
const packages = {
    code: 200,
    response_id: 'SUCCESS',
    data: [
        { name: 'haproxy', installed_version: '0.61', latest_version: '0.62', update_available: true },
        { name: 'pfBlockerNG-devel', installed_version: '3.2', latest_version: '3.2', update_available: false }
    ]
};

async function withCollector(handler, run) {
    const originalGet = axios.get;
    const warnings = [];
    axios.get = handler;
    const monitor = new PfsenseMonitor({
        instances: [{
            id: 'test',
            name: 'Test',
            enabled: true,
            baseUrl: 'https://pfsense.example.test',
            apiKey: 'secret-key',
            timeoutMs: 100
        }]
    }, { warn: (...args) => warnings.push(args) });
    try {
        await run(monitor.collectors[0], warnings);
    } finally {
        axios.get = originalGet;
        monitor.stopPolling();
    }
}

test('collects installed packages and exposes independent, copied snapshots', async () => {
    const requests = [];
    await withCollector(async (url, options) => {
        requests.push({ url, options });
        return { data: url.endsWith('/system/packages') ? packages : system };
    }, async collector => {
        const snapshot = await collector.poll();
        assert.equal(snapshot.status, 'online');
        assert.equal(snapshot.packageUpdates.status, 'online');
        assert.equal(snapshot.packageUpdates.lastSuccess, snapshot.packageUpdates.data.timestamp);
        assert.ok(!Number.isNaN(Date.parse(snapshot.packageUpdates.lastSuccess)));
        assert.deepEqual(snapshot.packageUpdates.data.packages, [
            { name: 'haproxy', version: '0.61', available_version: '0.62', update_available: true },
            { name: 'pfBlockerNG-devel', version: '3.2', available_version: '3.2', update_available: false }
        ]);
        assert.equal(snapshot.packageUpdates.data.packages_total, 2);
        assert.equal(snapshot.packageUpdates.data.updates_available, 1);
        snapshot.packageUpdates.data.packages[0].name = 'changed';
        assert.equal(collector.getSnapshot().packageUpdates.data.packages[0].name, 'haproxy');
        assert.equal(requests.length, 2);
        assert.ok(requests.some(request => request.url === 'https://pfsense.example.test/api/v2/system/packages'));
        for (const request of requests) {
            assert.equal(request.options.headers.get('X-API-Key'), 'secret-key');
            assert.equal(request.options.timeout, 100);
            assert.equal(request.options.maxRedirects, 0);
        }
    });
});

test('accepts empty package lists and an omitted optional latest version', async () => {
    for (const data of [[], [{ name: 'pkg', installed_version: '1', update_available: true }]]) {
        await withCollector(async url => ({
            data: url.endsWith('/system/packages') ? { data } : system
        }), async collector => {
            const result = (await collector.poll()).packageUpdates;
            assert.equal(result.status, 'online');
            assert.equal(result.data.packages_total, data.length);
            if (data.length) assert.equal(result.data.packages[0].available_version, null);
        });
    }
});

test('rejects invalid and incomplete package responses instead of reporting zero updates', async () => {
    const invalid = [
        null, { data: null }, { code: 500, data: [] }, { response_id: 'ERROR', data: [] },
        { data: [{ name: 'pkg', installed_version: '1', update_available: 'false' }] },
        { data: [{ name: 'pkg', installed_version: '1', latest_version: '', update_available: false }] },
        { data: [{ name: 'pkg', update_available: false }] },
        { data: [packages.data[0], packages.data[0]] }
    ];
    for (const data of invalid) {
        await withCollector(async url => ({
            data: url.endsWith('/system/packages') ? data : system
        }), async (collector, warnings) => {
            const snapshot = await collector.poll();
            assert.equal(snapshot.status, 'online');
            assert.equal(snapshot.packageUpdates.status, 'unavailable');
            assert.equal(snapshot.packageUpdates.data, null);
            assert.equal(snapshot.packageUpdates.lastSuccess, null);
            assert.match(snapshot.packageUpdates.lastError, /invalid response/i);
            assert.ok(warnings.some(([message]) => message === 'pfSense package poll failed'));
        });
    }
});

test('preserves the last successful package result on errors and recovers independently of system metrics', async () => {
    let phase = 0;
    await withCollector(async url => {
        if (url.endsWith('/system/packages')) {
            if (phase === 1) {
                const error = new Error('request with secret-key failed');
                error.response = { status: 401, data: { api_key: 'secret-key' } };
                throw error;
            }
            return { data: packages };
        }
        if (phase === 2) throw Object.assign(new Error('timeout'), { code: 'ECONNABORTED' });
        return { data: system };
    }, async (collector, warnings) => {
        const first = await collector.poll();
        phase = 1;
        const failed = await collector.poll();
        assert.equal(failed.status, 'online');
        assert.equal(failed.packageUpdates.status, 'unavailable');
        assert.match(failed.packageUpdates.lastError, /HTTP 401/);
        assert.deepEqual(failed.packageUpdates.data, first.packageUpdates.data);
        assert.equal(failed.packageUpdates.lastSuccess, first.packageUpdates.lastSuccess);
        assert.ok(!JSON.stringify(warnings).includes('secret-key'));
        phase = 2;
        const recovered = await collector.poll();
        assert.equal(recovered.status, 'unavailable');
        assert.match(recovered.lastError, /timed out/);
        assert.equal(recovered.packageUpdates.status, 'online');
        assert.equal(recovered.packageUpdates.lastError, null);
    });
});

test('reports package timeouts and connection failures explicitly', async () => {
    for (const [code, message] of [
        ['ECONNABORTED', /timed out/],
        ['ECONNREFUSED', /refused/],
        ['ENOTFOUND', /resolve/]
    ]) {
        await withCollector(async url => {
            if (url.endsWith('/system/packages')) throw Object.assign(new Error('failed'), { code });
            return { data: system };
        }, async collector => {
            const result = (await collector.poll()).packageUpdates;
            assert.equal(result.status, 'unavailable');
            assert.equal(result.data, null);
            assert.match(result.lastError, message);
        });
    }
});

test('marks both checks unavailable for invalid configuration without making a request', async () => {
    await withCollector(async () => {
        assert.fail('invalid URLs must not be requested');
    }, async collector => {
        for (const baseUrl of ['not a URL', 'http://pfsense.example.test', 'https://user:password@pfsense.example.test']) {
            collector.config.baseUrl = baseUrl;
            const result = await collector.poll();
            assert.equal(result.status, 'unavailable');
            assert.equal(result.packageUpdates.status, 'unavailable');
            assert.ok(result.packageUpdates.lastError);
            assert.equal(result.packageUpdates.data, null);
        }
    });
});
