import assert from 'node:assert/strict';
import test from 'node:test';
import axios from 'axios';
import { PfsenseMonitor } from '../backend/src/services/pfsenseCollector.js';

async function pollWithResponse(responseData) {
    const originalGet = axios.get;
    axios.get = async () => ({ data: responseData });

    const monitor = new PfsenseMonitor({
        instances: [{
            id: 'test',
            name: 'Test pfSense',
            enabled: true,
            baseUrl: 'https://pfsense.example.test',
            apiKey: 'test-key',
            timeoutMs: 5000
        }]
    }, { warn() {} });

    try {
        return await monitor.collectors[0].poll();
    } finally {
        axios.get = originalGet;
        monitor.stopPolling();
    }
}

test('normalizes metrics from the pfSense API data envelope', async () => {
    const snapshot = await pollWithResponse({
        code: 200,
        response_id: 'SUCCESS',
        data: {
            temp_c: 48.1,
            cpu_usage: 6.75,
            mem_usage: 14,
            swap_usage: 0,
            disk_usage: 1,
            mbuf_usage: null,
            cpu_load_avg: [0.21, 0.17, 0.12],
            cpu_model: 'Intel Celeron J4125',
            cpu_count: 4
        }
    });

    assert.equal(snapshot.status, 'online');
    assert.deepEqual(snapshot.metrics, {
        temperatureC: 48.1,
        cpuUsagePercent: 6.75,
        memoryUsagePercent: 14,
        swapUsagePercent: 0,
        diskUsagePercent: 1,
        mbufUsagePercent: null,
        cpuLoadAverage: [0.21, 0.17, 0.12],
        cpuModel: 'Intel Celeron J4125',
        cpuCount: 4
    });
});

test('continues to accept a flat response and rejects an invalid data envelope', async () => {
    const flatSnapshot = await pollWithResponse({ temp_c: 40, mbuf_usage: null });
    assert.equal(flatSnapshot.metrics.temperatureC, 40);
    assert.equal(flatSnapshot.metrics.mbufUsagePercent, null);

    const invalidSnapshot = await pollWithResponse({ code: 200, data: null });
    assert.equal(invalidSnapshot.status, 'unavailable');
    assert.match(invalidSnapshot.lastError, /Invalid pfSense API response data/);
});
