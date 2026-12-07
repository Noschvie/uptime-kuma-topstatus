import assert from 'node:assert/strict';
import test from 'node:test';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer } from 'vite';

test('package update UI distinguishes current, unavailable, stale, and disabled results', async () => {
    const server = await createServer({
        configFile: 'vite.config.js',
        server: { middlewareMode: true },
        appType: 'custom'
    });

    try {
        const { default: PackageUpdates } = await server.ssrLoadModule('/src/components/PfsensePackageUpdates.jsx');
        const render = packageUpdates => renderToStaticMarkup(React.createElement(PackageUpdates, { packageUpdates }));
        const data = {
            packages_total: 2,
            updates_available: 1,
            packages: [
                { name: 'haproxy', version: '1.0', available_version: '2.0', update_available: true },
                { name: 'other', version: '1.0', available_version: '1.0', update_available: false }
            ]
        };
        const timestamp = '2026-12-07T12:34:56Z';
        const current = render({ status: 'online', data, lastSuccess: timestamp });
        assert.match(current, /Installed packages/);
        assert.match(current, /Updates available/);
        assert.match(current, /haproxy/);
        assert.match(current, /Installed: 1\.0/);
        assert.match(current, /Available: 2\.0/);
        assert.doesNotMatch(current, /other/);
        assert.match(current, /Last successful package check:/);
        assert.match(current, /2026/);

        const missingVersion = render({
            status: 'online',
            data: { ...data, packages: [{ ...data.packages[0], available_version: null }] }
        });
        assert.match(missingVersion, /Available: Unknown/);

        const zero = render({ status: 'online', data: { packages_total: 0, updates_available: 0, packages: [] } });
        assert.match(zero, /No package updates available/);

        const stale = render({ status: 'unavailable', data, lastSuccess: timestamp, lastError: 'HTTP 401' });
        assert.match(stale, /Package update check unavailable: HTTP 401/);
        assert.match(stale, /last successful check, not the current status/);
        assert.match(stale, /haproxy/);
        assert.doesNotMatch(stale, /No package updates available/);

        const staleZero = render({ status: 'unavailable', data: { packages_total: 0, updates_available: 0, packages: [] } });
        assert.doesNotMatch(staleZero, /No package updates available/);
        assert.match(staleZero, /not the current status/);

        const unavailable = render(null);
        assert.match(unavailable, /Package update check unavailable/);
        assert.match(unavailable, /No successful check yet/);
        assert.doesNotMatch(unavailable, /No package updates available/);

        const disabled = render({ status: 'disabled', data: null });
        assert.match(disabled, /Package monitoring is disabled/);
        assert.doesNotMatch(disabled, /No package updates available/);
    } finally {
        await server.close();
    }
});
