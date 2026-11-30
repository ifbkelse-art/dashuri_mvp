import { loadEnv } from 'vite';
import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), '');
  return {
    base: '/app/',
    plugins: [react()],
    server: {
      port: 5175,
      strictPort: true,
      // Dev only: reach the hosted dev API through the dev server so CORS is not needed.
      proxy: env.DEV_API_TARGET
        ? { '/api': { target: env.DEV_API_TARGET, changeOrigin: true, rewrite: (p: string) => p.replace(/^\/api/, '') } }
        : undefined,
    },
    build: { sourcemap: false },
    test: { environment: 'jsdom', globals: true, setupFiles: ['./src/test/setup.ts'] },
  };
});
