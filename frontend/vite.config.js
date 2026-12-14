import {defineConfig} from 'vite';
import react from '@vitejs/plugin-react';
import path from 'path';
import {fileURLToPath} from 'url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));

export default defineConfig({
    plugins: [
        react(),
    ],
    server: {
        host: "127.0.0.1",
        port: 5173,
        proxy: {
            '/api/': {
                target: 'http://localhost:5003',
                changeOrigin: true,
            },
            '/socket.io': {
                target: 'http://localhost:5003',
                ws: true,
                changeOrigin: true,
            },
            '/ws/': {
                target: 'http://localhost:5003',
                ws: true,
                changeOrigin: true,
            },
        },
        hmr: true,
        fs: {
            allow: [path.resolve(__dirname, '..')],
        },
    },
});
