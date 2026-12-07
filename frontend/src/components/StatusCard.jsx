import { Card, CardContent, Typography, Box } from '@mui/material';
import PropTypes from 'prop-types';

export function StatusCard({ label, value, percentage, color, icon }) {
    return (
        <Card
            sx={{
                width: '100%',
                height: '100%',
                display: 'flex',
                flexDirection: 'column',
                overflow: 'visible',
                transition: 'all 0.3s',
                '&:hover': {
                    transform: 'scale(1.05)',
                    boxShadow: '0 12px 20px -5px rgba(0, 0, 0, 0.15)',
                }
            }}
            elevation={2}
        >
            {/* Gradient Header */}
            <Box
                sx={{
                    background: `linear-gradient(135deg, ${color.main} 0%, ${color.dark} 100%)`,
                    p: { xs: 2, sm: 2.5 },
                    flex: 1,
                    display: 'flex',
                    alignItems: 'center'
                }}
            >
                <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', width: '100%' }}>
                    <Box>
                        <Typography
                            variant="caption"
                            sx={{
                                color: 'white',
                                opacity: 0.9,
                                fontSize: { xs: '0.75rem', sm: '0.875rem' },
                                fontWeight: 600,
                                textTransform: 'uppercase',
                                letterSpacing: 0.5,
                                display: 'block',
                                mb: 0.5
                            }}
                        >
                            {label}
                        </Typography>
                        <Typography
                            sx={{
                                color: 'white',
                                fontWeight: 'bold',
                                fontSize: { xs: '2.5rem', sm: '3.5rem', lg: '4rem' },
                                lineHeight: 1
                            }}
                        >
                            {value}
                        </Typography>
                    </Box>

                    {/* Icon */}
                    <Box sx={{ opacity: 0.8, color: 'white', display: { xs: 'none', sm: 'block' } }}>
                        {icon}
                    </Box>
                </Box>
            </Box>

            {/* Footer mit Percentage */}
            <CardContent sx={{ p: { xs: 1.5, sm: 2 }, flexShrink: 0 }}>
                <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
                    <Typography
                        variant="body2"
                        sx={{
                            color: 'text.secondary',
                            fontSize: { xs: '0.75rem', sm: '0.875rem' },
                        }}
                    >
                        Percentage
                    </Typography>
                    <Typography
                        variant="body2"
                        sx={{
                            fontWeight: 'bold',
                            color: color.main,
                            fontSize: { xs: '0.75rem', sm: '0.875rem' },
                        }}
                    >
                        {percentage}%
                    </Typography>
                </Box>
            </CardContent>
        </Card>
    );
}

StatusCard.propTypes = {
    label: PropTypes.string.isRequired,
    value: PropTypes.number.isRequired,
    percentage: PropTypes.oneOfType([
        PropTypes.string,
        PropTypes.number
    ]).isRequired,
    color: PropTypes.shape({
        main: PropTypes.string.isRequired,
        dark: PropTypes.string.isRequired,
    }).isRequired,
    icon: PropTypes.node.isRequired,
};

export default StatusCard;