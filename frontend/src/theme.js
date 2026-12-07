import { createTheme } from '@mui/material/styles';

export const theme = createTheme({
    palette: {
        mode: 'light',
        primary: {
            main: '#667eea',
            light: '#764ba2',
            dark: '#5568d3',
        },
        secondary: {
            main: '#10b981',
            light: '#059669',
            dark: '#047857',
        },
        error: {
            main: '#ef4444',
            light: '#dc2626',
            dark: '#b91c1c',
        },
        warning: {
            main: '#f59e0b',
            light: '#d97706',
            dark: '#b45309',
        },
        info: {
            main: '#3b82f6',
            light: '#2563eb',
            dark: '#1d4ed8',
        },
        success: {
            main: '#10b981',
        },
        background: {
            default: '#f3f4f6',  // von blue-50
            paper: '#ffffff',
        },
    },
    typography: {
        fontFamily: [
            '-apple-system',
            'BlinkMacSystemFont',
            '"Segoe UI"',
            'Roboto',
            '"Helvetica Neue"',
            'Arial',
            'sans-serif',
        ].join(','),
        h1: {
            fontSize: '1.875rem',  // text-3xl
            fontWeight: 700,
            '@media (max-width:600px)': {
                fontSize: '1.25rem',  // text-xl mobile
            },
        },
        h2: {
            fontSize: '1.5rem',  // text-2xl
            fontWeight: 600,
            '@media (max-width:600px)': {
                fontSize: '1.125rem',  // text-lg mobile
            },
        },
        body2: {
            fontSize: '0.875rem',  // text-sm
            '@media (max-width:600px)': {
                fontSize: '0.75rem',  // text-xs mobile
            },
        },
    },
    shape: {
        borderRadius: 12,
    },
    components: {
        MuiCard: {
            styleOverrides: {
                root: {
                    boxShadow: '0 4px 6px rgba(0, 0, 0, 0.1)',
                    transition: 'all 0.3s ease',
                    '&:hover': {
                        transform: 'scale(1.05)',
                        boxShadow: '0 10px 25px rgba(0, 0, 0, 0.15)',
                    },
                },
            },
        },
        MuiButton: {
            styleOverrides: {
                root: {
                    textTransform: 'none',
                    borderRadius: 8,
                    fontWeight: 500,
                    padding: '12px 24px',
                },
            },
        },
        MuiChip: {
            styleOverrides: {
                root: {
                    borderRadius: 6,
                    fontWeight: 600,
                },
            },
        },
        MuiTab: {
            styleOverrides: {
                root: {
                    textTransform: 'none',
                    fontWeight: 500,
                    fontSize: '1rem',
                    '&.Mui-selected': {
                        fontWeight: 600,
                    },
                },
            },
        },
    },
});