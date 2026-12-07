function formatCheckTime(timestamp) {
    if (!timestamp) {
        return 'No successful check yet';
    }

    const date = new Date(timestamp);
    return Number.isNaN(date.getTime()) ? 'Unknown' : date.toLocaleString('de-DE');
}

function PfsensePackageUpdates({ packageUpdates }) {
    const status = packageUpdates?.status ?? 'unavailable';
    const data = packageUpdates?.data;
    const isCurrent = status === 'online' && data;
    const updates = data?.packages.filter(pkg => pkg.update_available) ?? [];

    return <section className="pfsense-packages" aria-label="Package updates">
        <div className="pfsense-packages-header">
            <h3>Package updates</h3>
            <span className={`pfsense-status pfsense-status-${isCurrent ? 'online' : status === 'disabled' ? 'disabled' : 'unavailable'}`}>
                <span className="pfsense-status-dot" />
                {isCurrent ? 'Available' : status === 'disabled' ? 'Disabled' : 'Unavailable'}
            </span>
        </div>

        {!isCurrent && status !== 'disabled' &&
            <p className="pfsense-package-notice pfsense-error">
                Package update check unavailable{packageUpdates?.lastError ? `: ${packageUpdates.lastError}` : '.'}
            </p>
        }
        {status === 'disabled' && <p className="pfsense-package-notice">Package monitoring is disabled.</p>}

        {data && <>
            {!isCurrent && <p className="pfsense-package-notice">Showing results from the last successful check, not the current status.</p>}
            <div className="pfsense-package-summary">
                <div><span>Installed packages</span><strong>{data.packages_total}</strong></div>
                <div><span>Updates available</span><strong>{data.updates_available}</strong></div>
            </div>
            {updates.length > 0
                ? <ul className="pfsense-package-list">
                    {updates.map(pkg => <li key={pkg.name}>
                        <strong>{pkg.name}</strong>
                        <span>Installed: {pkg.version} · Available: {pkg.available_version ?? 'Unknown'}</span>
                    </li>)}
                </ul>
                : isCurrent && <p className="pfsense-package-notice">No package updates available.</p>}
        </>}

        <p className="pfsense-package-time">
            Last successful package check: {formatCheckTime(packageUpdates?.lastSuccess)}
        </p>
    </section>;
}

export default PfsensePackageUpdates;
