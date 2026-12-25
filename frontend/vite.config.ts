import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
import wails from "@wailsio/runtime/plugins/vite";

// https://vitejs.dev/config/
export default defineConfig({
  server: {
    host: "127.0.0.1",
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
    // 「关于」页直接引用仓库里的 build/appicon.svg，开发服务器要能读到上一级目录。
    fs: { allow: [".."] },
  },
  plugins: [vue(), wails("./bindings")],
});
