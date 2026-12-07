import { useState, useEffect, useCallback } from 'react';

function TasmotaMonitor() {
    // Tasmota State
    const [tasmotaDevices, setTasmotaDevices] = useState([]);
    const [tasmotaConnected, setTasmotaConnected] = useState(false);
    const [tasmotaDeviceCount, setTasmotaDeviceCount] = useState(0);
    const [tasmotaLastUpdate, setTasmotaLastUpdate] = useState('');
    const [tasmotaLoading, setTasmotaLoading] = useState(true);
    const [tasmotaRefreshing, setTasmotaRefreshing] = useState(false);
    const [tasmotaError, setTasmotaError] = useState('');
    const [isInitialLoad, setIsInitialLoad] = useState(true);

    // Quick initial load timeout - mark as loaded after 1.5 seconds regardless
    useEffect(() => {
        const timer = setTimeout(() => {
            setIsInitialLoad(false);
        }, 1500);
        return () => clearTimeout(timer);
    }, []);

    // Load Tasmota devices
    const loadTasmotaDevices = useCallback(async () => {
        setTasmotaRefreshing(true);
        setTasmotaError('');

        try {
            const controller = new AbortController();
            const timeoutId = setTimeout(() => controller.abort(), 5000); // 5 second timeout

            const [devicesResponse, statusResponse] = await Promise.all([
                fetch('/api/tasmota/devices', { signal: controller.signal }),
                fetch('/api/tasmota/status', { signal: controller.signal })
            ]);

            clearTimeout(timeoutId);

            const devicesData = await devicesResponse.json();
            const statusData = await statusResponse.json();

            if (devicesData.success) {
                setTasmotaDevices(devicesData.devices || []);
                if (statusData.success) {
                    setTasmotaConnected(statusData.connected);
                    setTasmotaDeviceCount(statusData.deviceCount);
                }
                const now = new Date();
                setTasmotaLastUpdate(`Last Update: ${now.toLocaleTimeString('de-DE')}`);
                setTasmotaLoading(false);
                setIsInitialLoad(false);
            }
        } catch (error) {
            console.error('❌ Tasmota Error:', error);
            setTasmotaError(`Error loading devices: ${error.message}`);
            setTasmotaConnected(false);
            setIsInitialLoad(false);
        } finally {
            setTasmotaRefreshing(false);
        }
    }, []);

    // Auto-refresh
    useEffect(() => {
        loadTasmotaDevices();
        const interval = setInterval(loadTasmotaDevices, 10000);
        return () => clearInterval(interval);
    }, [loadTasmotaDevices]);

    return (
        <div className="tasmota-page fade-in">
            {/* Tasmota Header */}
            <div className="tasmota-header">
                <div className="flex items-center justify-between flex-wrap gap-2 sm:gap-4">
                    <div className="flex items-center gap-2 sm:gap-4">
                        <svg className="w-8 h-8 sm:w-10 sm:h-10 text-indigo-600" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                            <path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M13 10V3L4 14h7v7l9-11h-7z"></path>
                        </svg>
                        <div>
                            <h1 className="text-xl sm:text-3xl font-bold text-gray-900">Tasmota Device Monitor</h1>
                            <p className="text-xs sm:text-base text-gray-600">Real-time Device Monitoring</p>
                        </div>
                    </div>

                    {/* Status Badges */}
                    <div className="flex items-center gap-2 sm:gap-4">
                        {/* Connection Status */}
                        <div className={`flex items-center gap-1 sm:gap-2 px-2 sm:px-4 py-1 sm:py-2 rounded-full ${tasmotaConnected ? 'bg-green-100' : 'bg-gray-100'}`}>
                            {tasmotaConnected ? (
                                <>
                                    <div className="relative">
                                        <div className="w-2 h-2 sm:w-3 sm:h-3 rounded-full bg-green-600"></div>
                                        <div className="absolute top-0 left-0 w-2 h-2 sm:w-3 sm:h-3 rounded-full bg-green-600 opacity-75 pulse-ring"></div>
                                    </div>
                                    <span className="text-xs sm:text-sm font-medium text-green-700">Connected</span>
                                </>
                            ) : (
                                <>
                                    <div className="w-2 h-2 sm:w-3 sm:h-3 rounded-full bg-gray-400"></div>
                                    <span className="text-xs sm:text-sm font-medium text-gray-600">
                    {isInitialLoad ? 'Connecting...' : 'Disconnected'}
                  </span>
                                </>
                            )}
                        </div>

                        {/* Device Count */}
                        <div className="flex items-center gap-1 sm:gap-2 px-2 sm:px-4 py-1 sm:py-2 rounded-full bg-gray-100">
              <span className="text-xs sm:text-sm font-medium text-gray-600">
                Devices: <span className="font-bold">{tasmotaDeviceCount > 0 ? tasmotaDeviceCount : '-'}</span>
              </span>
                        </div>
                    </div>
                </div>

                {/* Last Update */}
                <div className="mt-2 sm:mt-4 pt-2 sm:pt-4 border-t border-gray-200">
                    <p className="text-xs sm:text-sm text-gray-500">
                        <span>{tasmotaLastUpdate || 'Waiting for data...'}</span>
                        {tasmotaRefreshing && (
                            <span className="refresh-indicator" style={{ display: 'inline-block' }}> • ⟳</span>
                        )}
                    </p>
                </div>
            </div>

            {/* Error Display */}
            {tasmotaError && (
                <div style={{
                    background: '#ffebee',
                    color: '#c62828',
                    padding: '15px',
                    borderRadius: '6px',
                    marginBottom: '20px',
                    borderLeft: '4px solid #c62828'
                }}>
                    ⚠️ {tasmotaError}
                </div>
            )}

            {/* Devices Container */}
            <div className="devices-container fade-in">
                {tasmotaLoading ? (
                    <div className="loading">
                        <div className="refresh-indicator" style={{ fontSize: '2em' }}>⟳</div>
                        <p>Loading Devices...</p>
                    </div>
                ) : tasmotaDevices.length === 0 ? (
                    <div className="no-devices">
                        <svg style={{ width: '80px', height: '80px', marginBottom: '20px', opacity: 0.3 }} viewBox="0 0 24 24" fill="currentColor">
                            <path d="M12 2C6.48 2 2 6.48 2 12s4.48 10 10 10 10-4.48 10-10S17.52 2 12 2zm1 15h-2v-2h2v2zm0-4h-2V7h2v6z"/>
                        </svg>
                        <h3>No Devices Found</h3>
                        <p>Waiting for Tasmota devices in the network...</p>
                    </div>
                ) : (
                    <div style={{ overflowX: 'auto' }}>
                        <table className="tasmota-table">
                            <thead>
                            <tr>
                                <th>Device name</th>
                                <th>Version</th>
                                <th>Hostname</th>
                                <th>IP address</th>
                                <th style={{ textAlign: 'right' }}>Uptime</th>
                            </tr>
                            </thead>
                            <tbody>
                            {tasmotaDevices.map((device, index) => (
                                <tr key={index}>
                                    <td>{device.devicename || '-'}</td>
                                    <td>{device.version || '-'}</td>
                                    <td>{device.hostname || '-'}</td>
                                    <td>
                                        <a href={`http://${device.ipaddress}`} target="_blank" rel="noopener noreferrer">
                                            {device.ipaddress}
                                        </a>
                                    </td>
                                    <td style={{ textAlign: 'right' }}>
                      <span
                          className="uptime-highlight"
                          style={device.highlightColor ? { color: device.highlightColor } : {}}
                      >
                        {device.uptime}
                      </span>
                                    </td>
                                </tr>
                            ))}
                            </tbody>
                        </table>
                    </div>
                )}
            </div>
        </div>
    );
}

export default TasmotaMonitor;