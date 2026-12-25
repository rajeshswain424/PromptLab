import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

export default defineConfig({
  plugins: [react()],
  server: {
    // The page runs on port 5173 and the Go server on 8081. Browsers block calls
    // between different ports by default (this is called CORS). With this proxy the
    // page calls "/api/..." on its own port, and Vite passes it on to Go.
    proxy: {
      "/api": "http://127.0.0.1:8081",
    },
  },
});
