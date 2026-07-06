import './app.css';
import App from './App.svelte';

console.info(`Madok.Media web build: ${__BUILD_TS__}`);

// TV mode via ?tv=1
if (new URLSearchParams(window.location.search).get('tv') === '1') {
  document.documentElement.setAttribute('data-tv', '1');
}

const app = new App({ target: document.getElementById('app')! });
export default app;
