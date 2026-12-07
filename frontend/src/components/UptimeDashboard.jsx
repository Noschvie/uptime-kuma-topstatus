import { useState, useEffect, useCallback } from 'react';

function UptimeDashboard({ socket }) {
    // State Management
    const [metrics, setMetrics] = useState({
        UP: 0,
        DOWN: 0,
        MAINTENANCE: 0,
        PENDING: 0,
        Timestamp: '00:00:00'
    });
    const [wsConnected, setWsConnected] = useState(false);
    const [mqttConnected, setMqttConnected] = useState(false);
    const [lastUpdate, setLastUpdate] = useState('');
    const [isInitialLoad, setIsInitialLoad] = useState(true);

    // Quick initial load timeout - mark as loaded after 1 second regardless
    useEffect(() => {
        const timer = setTimeout(() => {
            setIsInitialLoad(false);
        }, 1000);
        return () => clearTimeout(timer);
    }, []);

    // Calculated values
    const total = metrics.UP + metrics.DOWN + metrics.MAINTENANCE + metrics.PENDING;
    const upPercentage = total > 0 ? Number(((metrics.UP / total) * 100).toFixed(1)) : 0;

    const statusData = [
        {
            name: 'up',
            label: 'Services UP',
            value: metrics.UP,
            color: 'bg-green-500',
            gradient: 'gradient-success',
            icon: (
                <svg className="w-10 h-10 sm:w-16 sm:h-16 text-white opacity-80" fill="currentColor" viewBox="0 0 20 20">
                    <path fillRule="evenodd" d="M10 18a8 8 0 100-16 8 8 0 000 16zm3.707-9.293a1 1 0 00-1.414-1.414L9 10.586 7.707 9.293a1 1 0 00-1.414 1.414l2 2a1 1 0 001.414 0l4-4z" clipRule="evenodd"></path>
                </svg>
            )
        },
        {
            name: 'down',
            label: 'Services DOWN',
            value: metrics.DOWN,
            color: 'bg-red-500',
            gradient: 'gradient-danger',
            icon: (
                <svg className="w-10 h-10 sm:w-16 sm:h-16 text-white opacity-80" fill="currentColor" viewBox="0 0 20 20">
                    <path fillRule="evenodd" d="M10 18a8 8 0 100-16 8 8 0 000 16zM8.707 7.293a1 1 0 00-1.414 1.414L8.586 10l-1.293 1.293a1 1 0 101.414 1.414L10 11.414l1.293 1.293a1 1 0 001.414-1.414L11.414 10l1.293-1.293a1 1 0 00-1.414-1.414L10 8.586 8.707 7.293z" clipRule="evenodd"></path>
                </svg>
            )
        },
        {
            name: 'maintenance',
            label: 'Maintenance',
            value: metrics.MAINTENANCE,
            color: 'bg-yellow-500',
            gradient: 'gradient-warning',
            icon: (
                <svg className="w-10 h-10 sm:w-16 sm:h-16 text-white opacity-80" fill="currentColor" viewBox="0 0 20 20">
                    <path fillRule="evenodd" d="M11.49 3.17c-.38-1.56-2.6-1.56-2.98 0a1.532 1.532 0 01-2.286.948c-1.372-.836-2.942.734-2.106 2.106.54.886.061 2.042-.947 2.287-1.561.379-1.561 2.6 0 2.978a1.532 1.532 0 01.947 2.287c-.836 1.372.734 2.942 2.106 2.106a1.532 1.532 0 012.287.947c.379 1.561 2.6 1.561 2.978 0a1.533 1.533 0 012.287-.947c1.372.836 2.942-.734 2.106-2.106a1.533 1.533 0 01.947-2.287c1.561-.379 1.561-2.6 0-2.978a1.532 1.532 0 01-.947-2.287c.836-1.372-.734-2.942-2.106-2.106a1.532 1.532 0 01-2.287-.947zM10 13a3 3 0 100-6 3 3 0 000 6z" clipRule="evenodd"></path>
                </svg>
            )
        },
        {
            name: 'pending',
            label: 'Pending',
            value: metrics.PENDING,
            color: 'bg-blue-500',
            gradient: 'gradient-primary',
            icon: (
                <svg className="w-10 h-10 sm:w-16 sm:h-16 text-white opacity-80" fill="currentColor" viewBox="0 0 20 20">
                    <path fillRule="evenodd" d="M10 18a8 8 0 100-16 8 8 0 000 16zm1-12a1 1 0 10-2 0v4a1 1 0 00.293.707l2.828 2.829a1 1 0 101.415-1.415L11 9.586V6z" clipRule="evenodd"></path>
                </svg>
            )
        }
    ];

    // Load initial metrics
    const loadMetrics = useCallback(async () => {
        try {
            const controller = new AbortController();
            const timeoutId = setTimeout(() => controller.abort(), 5000); // 5 second timeout

            const response = await fetch('/api/metrics', { signal: controller.signal });
            clearTimeout(timeoutId);

            if (!response.ok) throw new Error(`HTTP error! status: ${response.status}`);
            const data = await response.json();
            const loadedMetrics = data.metrics || {
                UP: 0,
                DOWN: 0,
                MAINTENANCE: 0,
                PENDING: 0,
                Timestamp: new Date().toLocaleTimeString('de-DE')
            };
            setMetrics(loadedMetrics);
            setLastUpdate(`Last Update: ${new Date().toLocaleString('de-DE')}`);
            setIsInitialLoad(false);
        } catch (error) {
            console.error('❌ Failed to load metrics:', error);
            // Set default values but continue rendering
            setMetrics({
                UP: 0,
                DOWN: 0,
                MAINTENANCE: 0,
                PENDING: 0,
                Timestamp: '00:00:00'
            });
            setIsInitialLoad(false);
        }
    }, []);

    // WebSocket event handlers
    useEffect(() => {
        // Guard: exit if socket is not ready
        if (!socket) {
            console.warn('⚠️ Socket not initialized yet');
            return;
        }

        const handleConnect = () => {
            console.log('✅ WebSocket connected');
            setWsConnected(true);
        };

        const handleDisconnect = () => {
            console.log('❌ WebSocket disconnected');
            setWsConnected(false);
        };

        const handleMetricsUpdate = (newMetrics) => {
            console.log('📊 Metrics update:', newMetrics);
            setMetrics(newMetrics);
            setLastUpdate(`Last Update: ${new Date().toLocaleString('de-DE')}`);
        };

        const handleMqttStatus = (data) => {
            console.log('📡 MQTT status:', data.status);
            setMqttConnected(data.status === 'connected');
        };

        // Prüfe den initialen Socket-Status
        if (socket.connected) {
            console.log('✅ Socket bereits verbunden beim Mount');
            setWsConnected(true);

            // Fordere aktuellen MQTT-Status an
            socket.emit('request_mqtt_status');
        }

        socket.on('connect', handleConnect);
        socket.on('disconnect', handleDisconnect);
        socket.on('metrics_update', handleMetricsUpdate);
        socket.on('mqtt_status', handleMqttStatus);

        // Load initial data immediately (don't wait for socket)
        loadMetrics();

        return () => {
            socket.off('connect', handleConnect);
            socket.off('disconnect', handleDisconnect);
            socket.off('metrics_update', handleMetricsUpdate);
            socket.off('mqtt_status', handleMqttStatus);
        };
    }, [socket, loadMetrics]);

    return (
        <div className="fade-in">
            {/* Header */}
            <div className="bg-white rounded-xl shadow-xl p-3 sm:p-6 mb-4 sm:mb-8 fade-in">
                <div className="flex items-center justify-between flex-wrap gap-2 sm:gap-4">
                    <div className="flex items-center gap-2 sm:gap-4">
                        <svg className="w-8 h-8 sm:w-10 sm:h-10 text-indigo-600" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                            <path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M9 19v-6a2 2 0 00-2-2H5a2 2 0 00-2 2v6a2 2 0 002 2h2a2 2 0 002-2zm0 0V9a2 2 0 012-2h2a2 2 0 012 2v10m-6 0a2 2 0 002 2h2a2 2 0 002-2m0 0V5a2 2 0 012-2h2a2 2 0 012 2v14a2 2 0 01-2 2h-2a2 2 0 01-2-2z"></path>
                        </svg>
                        <div>
                            <h1 className="text-xl sm:text-3xl font-bold text-gray-900">Uptime Kuma Topstatus</h1>
                            <p className="text-xs sm:text-base text-gray-600">Real-time Monitoring Dashboard</p>
                        </div>
                    </div>

                    {/* Status Badges */}
                    <div className="flex items-center gap-2 sm:gap-4">
                        {/* WebSocket Status */}
                        <div className={`flex items-center gap-1 sm:gap-2 px-2 sm:px-4 py-1 sm:py-2 rounded-full ${wsConnected ? 'bg-green-100' : 'bg-gray-100'}`}>
                            {wsConnected ? (
                                <>
                                    <div className="relative">
                                        <div className="w-2 h-2 sm:w-3 sm:h-3 rounded-full bg-green-600"></div>
                                        <div className="absolute top-0 left-0 w-2 h-2 sm:w-3 sm:h-3 rounded-full bg-green-600 opacity-75 pulse-ring"></div>
                                    </div>
                                    <span className="text-xs sm:text-sm font-medium text-green-700">Connected</span>
                                </>
                            ) : (
                                <>
                                    <div className="relative">
                                        <div className="w-2 h-2 sm:w-3 sm:h-3 rounded-full bg-gray-400"></div>
                                        {isInitialLoad && (
                                            <div className="absolute top-0 left-0 w-2 h-2 sm:w-3 sm:h-3 rounded-full bg-gray-400 opacity-75 pulse-ring"></div>
                                        )}
                                    </div>
                                    <span className="text-xs sm:text-sm font-medium text-gray-600">
                    {isInitialLoad ? 'Connecting...' : 'Disconnected'}
                  </span>
                                </>
                            )}
                        </div>

                        {/* MQTT Status */}
                        <div className={`flex items-center gap-1 sm:gap-2 px-2 sm:px-4 py-1 sm:py-2 rounded-full ${mqttConnected ? 'bg-blue-100' : 'bg-gray-100'}`}>
                            {mqttConnected ? (
                                <>
                                    <div className="relative">
                                        <div className="w-2 h-2 sm:w-3 sm:h-3 rounded-full bg-blue-600"></div>
                                        <div className="absolute top-0 left-0 w-2 h-2 sm:w-3 sm:h-3 rounded-full bg-blue-600 opacity-75 pulse-ring"></div>
                                    </div>
                                    <span className="text-xs sm:text-sm font-medium text-blue-700">MQTT online</span>
                                </>
                            ) : (
                                <>
                                    <div className="w-2 h-2 sm:w-3 sm:h-3 rounded-full bg-gray-400"></div>
                                    <span className="text-xs sm:text-sm font-medium text-gray-600">MQTT offline</span>
                                </>
                            )}
                        </div>
                    </div>
                </div>

                {/* Last Update */}
                <div className="mt-2 sm:mt-4 pt-2 sm:pt-4 border-t border-gray-200">
                    <p className="text-xs sm:text-sm text-gray-500">
                        <span>{lastUpdate || 'Waiting for data...'}</span> •
                        <span> Metrics Time: <span>{metrics.Timestamp}</span></span>
                    </p>
                </div>
            </div>

            {/* Overview Card */}
            <div className="bg-white rounded-xl shadow-xl p-3 sm:p-6 mb-4 sm:mb-8 fade-in">
                <h2 className="text-lg sm:text-2xl font-bold text-gray-900 mb-2 sm:mb-4">Overview</h2>
                <div className="grid grid-cols-1 md:grid-cols-3 gap-4 sm:gap-6">
                    <div>
                        <p className="text-gray-600 text-xs sm:text-sm font-medium mb-2">Total Services</p>
                        <p className="text-3xl sm:text-5xl font-bold text-indigo-600 overview-number">{total}</p>
                    </div>
                    <div>
                        <p className="text-gray-600 text-xs sm:text-sm font-medium mb-2">Uptime</p>
                        <p className="text-3xl sm:text-5xl font-bold text-green-600 overview-number">{upPercentage}%</p>
                    </div>
                    <div>
                        <p className="text-gray-600 text-xs sm:text-sm font-medium mb-2">Health Status</p>
                        <div className="mt-3">
                            <div style={{
                                height: '1rem',
                                backgroundColor: '#e5e7eb',
                                borderRadius: '9999px',
                                overflow: 'hidden',
                                display: 'flex'
                            }}>
                                <div style={{
                                    width: `${upPercentage}%`,
                                    backgroundColor: '#22c55e',
                                    transition: 'width 0.5s ease',
                                    height: '100%'
                                }}></div>
                            </div>
                        </div>
                    </div>
                </div>
            </div>

            {/* Status Cards Grid */}
            <div className="grid grid-cols-2 lg:grid-cols-4 gap-3 sm:gap-6 mb-4 sm:mb-8">
                {statusData.map((status) => {
                    const percentage = total > 0 ? ((status.value / total) * 100).toFixed(1) : 0;
                    return (
                        <div key={status.name} className="bg-white rounded-xl shadow-xl overflow-hidden fade-in transition-all duration-300 hover:scale-105 hover:shadow-2xl">
                            <div className={`${status.gradient} p-4 sm:p-6`}>
                                <div className="flex items-center justify-between">
                                    <div>
                                        <p className="text-white text-xs sm:text-sm font-medium opacity-90">{status.label}</p>
                                        <p className="text-2xl sm:text-5xl font-bold text-white mt-2 status-card-number">{status.value}</p>
                                    </div>
                                    {status.icon}
                                </div>
                            </div>
                            <div className="bg-white px-4 sm:px-6 py-3 sm:py-4">
                                <div className="flex items-center justify-between text-xs sm:text-sm">
                                    <span className="text-gray-600">Percentage</span>
                                    <span className={`font-bold ${status.color.replace('bg-', 'text-')}`}>{percentage}%</span>
                                </div>
                            </div>
                        </div>
                    );
                })}
            </div>

            {/* Footer */}
            <div className="mt-4 sm:mt-8 text-center text-gray-500 text-xs sm:text-sm">
                <p>Uptime Kuma Topstatus Dashboard v2026.09.08 &copy; 2026</p>
            </div>
        </div>
    );
}

export default UptimeDashboard;
