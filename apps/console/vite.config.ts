import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// Console do dono da plataforma (CD-00): outro app, outro bundle, outro host (console.nitrouserp.com). Não faz parte do JS do ERP.
const api = process.env.NITROUS_API_URL ?? "http://localhost:8080";

export default defineConfig({
  plugins: [react()],
  // o gancho de consulta vem do ERP (apps/web): o React tem de ser um só
  resolve: { dedupe: ["react", "react-dom"] },
  server: { port: 5174, strictPort: true, proxy: { "/v1": api } },
  preview: { port: 5174, strictPort: true, proxy: { "/v1": api } },
  build: { target: "es2022", sourcemap: false },
});
