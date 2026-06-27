// External init script (no inline JS) so a strict CSP `script-src 'self'` works.
window.addEventListener('load', function () {
  window.ui = SwaggerUIBundle({
    url: '/api/v1/openapi.json',
    dom_id: '#swagger-ui',
  });
});
