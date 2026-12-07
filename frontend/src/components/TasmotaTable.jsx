import { DataGrid } from '@mui/x-data-grid';
import { Box, Chip, Link } from '@mui/material';

const columns = [
    {
        field: 'devicename',
        headerName: 'Device Name',
        flex: 1,
        minWidth: 150
    },
    {
        field: 'version',
        headerName: 'Version',
        width: 120
    },
    {
        field: 'hostname',
        headerName: 'Hostname',
        flex: 1,
        minWidth: 150
    },
    {
        field: 'ipaddress',
        headerName: 'IP Address',
        width: 150,
        renderCell: (params) => (
            <Link
                href={`http://${params.value}`}
                target="_blank"
                rel="noopener noreferrer"
            >
                {params.value}
            </Link>
        ),
    },
    {
        field: 'uptime',
        headerName: 'Uptime',
        width: 150,
        align: 'right',
        headerAlign: 'right',
        renderCell: (params) => (
            <Chip
                label={params.value}
                size="small"
                sx={{
                    fontWeight: 600,
                    color: params.row.highlightColor || 'inherit'
                }}
            />
        ),
    },
];

export function TasmotaTable({ devices, loading }) {
    return (
        <Box sx={{ height: 600, width: '100%' }}>
            <DataGrid
                rows={devices}
                columns={columns}
                getRowId={(row) => row.ipaddress}
                loading={loading}
                pageSize={10}
                rowsPerPageOptions={[10, 25, 50]}
                disableSelectionOnClick
                sx={{
                    '& .MuiDataGrid-root': {
                        border: 'none',
                    },
                    '& .MuiDataGrid-columnHeaders': {
                        background: 'linear-gradient(135deg, #667eea 0%, #764ba2 100%)',
                        color: 'white',
                        fontSize: '1rem',
                        fontWeight: 600,
                    },
                }}
            />
        </Box>
    );
}