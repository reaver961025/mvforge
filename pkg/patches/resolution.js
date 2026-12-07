/* MVForgeResolution.js — parche mvforge: escalado dinámico de resolución
 * (patch v1.0.0). Compatibilidad primero: NO anula ninguna función del
 * motor, solo ajusta el CSS del canvas:
 *   - image-rendering: pixelated → upscale nítido en pantallas grandes
 *     (sin el difuminado bilineal de siempre);
 *   - object-fit: contain → letterbox con fondo negro que respeta el
 *     aspecto lógico (816x624) aunque la ventana tenga otra proporción.
 * Funciona sobre el CoreScript original y sobre distribuciones comunitarias
 * (RPG-MV-Ace), porque no toca JavaScript del motor.
 */
(function() {
  'use strict';
  if (document.getElementById('mvforge-resolution-style')) {
    return;
  }
  var style = document.createElement('style');
  style.id = 'mvforge-resolution-style';
  style.textContent =
    'body { background: #000; }' +
    'canvas { image-rendering: pixelated; image-rendering: crisp-edges;' +
    ' object-fit: contain; background: #000; margin: auto; }';
  document.head.appendChild(style);
})();
