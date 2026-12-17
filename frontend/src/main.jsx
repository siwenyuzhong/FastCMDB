import React from 'react';
import ReactDOM from 'react-dom/client';
import App from './App';
import {initRuntimeConfig, getLoginPageBranding, resolveBrandImageUrl} from './config';
import 'bootstrap-icons/font/bootstrap-icons.css';
import './assets/fonts.css';
import './App.css';

initRuntimeConfig().then(() => {
    // 品牌信息只有一份来源：后端 local_config.yaml 的 LOGIN_PAGE（env.js 仅在后端不可达时兜底），
    // 取值逻辑统一收在 config.js，这里不再各自拼 env/runtime 优先级。
    const branding = getLoginPageBranding() || {};
    if (branding.brand_title) {
        document.title = branding.brand_title;
    }
    // 站点图标同样跟随后端配置（local_config.yaml 里写的是 ./config/imgs/xxx，浏览器需用绝对路径）
    if (branding.brand_icon) {
        const href = resolveBrandImageUrl(branding.brand_icon);
        let link = document.querySelector("link[rel~='icon']");
        if (!link) {
            link = document.createElement('link');
            link.rel = 'icon';
            document.head.appendChild(link);
        }
        link.href = href;
    }
    ReactDOM.createRoot(document.getElementById('root')).render(<App />);
});
