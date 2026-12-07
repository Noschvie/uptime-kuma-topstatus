import { useCallback, useEffect, useState } from 'react';
import PfsensePackageUpdates from './PfsensePackageUpdates';

const metricDefinitions = [
    ['System temperature', 'temperatureC', '°C'],
    ['CPU usage', 'cpuUsagePercent', '%'],
    ['Memory usage', 'memoryUsagePercent', '%']
];

function formatValue(value, unit) {
    if (value === null || value === undefined) {
        return '—';
    }

    return `${value}${unit}`;
}

function PfsenseMonitor({ socket }) {
    const [devices, setDevices] = useState([]);
    const [enabled, setEnabled] = useState(false);
    const [error, setError] = useState('');

    const loadDevices = useCallback(async () => {
        try {
            const response = await fetch('/api/pfsense/devices');
            if (!response.ok) {
                setError(`Could not load pfSense status: HTTP ${response.status}`);
                return;
            }

            const data = await response.json();
            setEnabled(data.enabled);
            setDevices(data.devices ?? []);
            setError('');
        } catch (loadError) {
            setError(`Could not load pfSense status: ${loadError.message}`);
        }
    }, []);

    useEffect(() => {
        void loadDevices();
        const interval = setInterval(() => void loadDevices(), 60000);
        return () => clearInterval(interval);
    }, [loadDevices]);

    useEffect(() => {
        if (!socket) {
            return undefined;
        }

        const handleUpdate = data => {
            setDevices(data.devices ?? []);
            setEnabled((data.devices ?? []).length > 0);
        };

        socket.on('pfsense_devices_update', handleUpdate);
        return () => socket.off('pfsense_devices_update', handleUpdate);
    }, [socket]);

    const statusLabel = {
        online: 'Online',
        unavailable: 'Unavailable',
        disabled: 'Disabled',
        connecting: 'Connecting'
    };

    return <main className="pfsense-page fade-in">
        <header className="pfsense-page-header">
            <h1>pfSense Monitoring</h1>
            <p>{devices.length} configured instance{devices.length === 1 ? '' : 's'}</p>
        </header>

        {!enabled && !error &&
            <p className="pfsense-message">
                pfSense monitoring is disabled. Configure config/pfsense.json or the legacy single-instance settings.
            </p>
        }
        {error && <p className="pfsense-message pfsense-error">{error}</p>}

        <div className="pfsense-device-list">
            {devices.map(device => {
                const status = device.status ?? 'connecting';
                return <section className="pfsense-card" key={device.id}>
                    <header className="pfsense-card-header">
                        <div>
                            <h2>{device.name}</h2>
                            <p>{device.hostname || 'Firewall system status'}</p>
                        </div>
                        <span className={`pfsense-status pfsense-status-${status}`}>
                            <span className="pfsense-status-dot" />
                            {statusLabel[status] || status}
                        </span>
                    </header>

                    {device.lastError && <p className="pfsense-message pfsense-error">{device.lastError}</p>}

                    {device.metrics &&
                        <div className="pfsense-metrics">
                            {metricDefinitions.map(([label, key, unit]) =>
                                <div className="pfsense-metric" key={key}>
                                    <span>{label}</span>
                                    <strong>{formatValue(device.metrics[key], unit)}</strong>
                                </div>
                            )}
                            <div className="pfsense-metric">
                                <span>CPU load average (1 / 5 / 15 min)</span>
                                <strong>
                                    {device.metrics.cpuLoadAverage
                                        ? device.metrics.cpuLoadAverage.map(value => formatValue(value, '')).join(' / ')
                                        : '—'}
                                </strong>
                            </div>
                            <div className="pfsense-system-info">
                                {device.metrics.cpuModel || 'CPU model unavailable'}
                                {device.metrics.cpuCount ? ` · ${device.metrics.cpuCount} CPUs` : ''}
                            </div>
                        </div>
                    }

                    <PfsensePackageUpdates packageUpdates={device.packageUpdates} />

                    <footer className="pfsense-updated">
                        Last successful update: {device.lastSuccess
                            ? new Intl.DateTimeFormat('de-DE').format(new Date(device.lastSuccess))
                                // new Date(device.lastSuccess).toLocaleString('de-DE')
                            : 'No data yet'}
                    </footer>
                </section>
            })}
        </div>
    </main>
}

export default PfsenseMonitor;
