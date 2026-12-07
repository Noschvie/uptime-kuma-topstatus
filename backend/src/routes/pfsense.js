import express from 'express';

function createPfsenseRouter({ getPfsenseCollector }) {
    const router = express.Router();

    router.get('/devices', (req, res) => {
        const collector = getPfsenseCollector();
        if (!collector) {
            return res.status(503).json({
                success: false,
                error: 'pfSense collector not ready',
                devices: []
            });
        }

        res.json({
            success: true,
            enabled: collector.config.instances.length > 0,
            devices: collector.getSnapshots(),
            timestamp: new Date().toISOString()
        });
    });

    return router;
}

export { createPfsenseRouter };
