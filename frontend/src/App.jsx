import { useState } from 'react';
import io from 'socket.io-client';
import UptimeDashboard from './components/UptimeDashboard';
import TasmotaMonitor from './components/TasmotaMonitor';
import PfsenseMonitor from './components/PfsenseMonitor';
import './App.css';

// Initialize Socket.IO connection - simple global instance
const socket = io({
    transports: ['websocket', 'polling'],
    reconnection: true,
    reconnectionAttempts: 5,
    reconnectionDelay: 1000
});

function App() {
    const [activeTab, setActiveTab] = useState('uptime-kuma');

    return <div className="app-background">
            <div
                className="app-shell"
                style={{
                    marginLeft: 'auto',
                    marginRight: 'auto',
                    width: '100%',
                    maxWidth: '1280px',
                    paddingLeft: '16px',
                    paddingRight: '16px',
                    paddingTop: '16px'
                }}
            >

                {/* Tab Navigation */}
                <div className="tab-navigation fade-in">
                    <button
                        className={`tab-button ${activeTab === 'uptime-kuma' ? 'active' : ''}`}
                        onClick={() => setActiveTab('uptime-kuma')}
                    >
                        📊 Uptime Kuma
                    </button>
                    <button
                        className={`tab-button ${activeTab === 'tasmota' ? 'active' : ''}`}
                        onClick={() => setActiveTab('tasmota')}
                    >
                        🔌 Tasmota Monitor
                    </button>
                    <button
                        className={`tab-button ${activeTab === 'pfsense' ? 'active' : ''}`}
                        onClick={() => setActiveTab('pfsense')}
                    >
                        🛡️ pfSense
                    </button>
                </div>

                {/* Uptime Kuma Page */}
                {activeTab === 'uptime-kuma' && <UptimeDashboard socket={socket} />}

                {/* Tasmota Monitor Page */}
                {activeTab === 'tasmota' && <TasmotaMonitor />}

                {activeTab === 'pfsense' && <PfsenseMonitor socket={socket} />}
            </div>
        </div>;
}

export default App;
