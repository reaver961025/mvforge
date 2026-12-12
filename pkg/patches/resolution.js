/* MVForgeResolution.js — parche mvforge: resolución correcta en runtimes
 * sin NW.js (patch v2.0.0).
 *
 * El problema: en NW.js el motor activa su modo stretch
 * (Graphics._defaultStretchMode() devuelve Utils.isNwjs() ||
 * Utils.isMobileDevice()), y con stretch el canvas escala a la ventana con
 * aspecto preservado y entrada de puntero correcta (pageToCanvasX/Y dividen
 * por Graphics._realScale). Los runtimes de mvforge (cef, wry) sirven el
 * juego por file:// o rpgmv:// SIN Node, así que Utils.isNwjs() es false:
 * el motor queda en escala fija 1.0 y el canvas se recorta o se ve pequeño
 * cuando la ventana no coincide exactamente con la resolución del juego
 * (p. ej. el launcher CEF abre 800x600 para un juego 816x624).
 *
 * La solución: paridad con NW.js activando el MODO STRETCH DEL PROPIO
 * MOTOR, no una reimplementación. Se envuelve Graphics._defaultStretchMode
 * para que devuelva true cuando el motor llame a Graphics.initialize, y si
 * el motor ya inicializó se activa a posteriori. Centrado, letterbox,
 * reescalado al redimensionar la ventana y mapeo del puntero los hace el
 * CoreScript original sin tocarlo (MVForge no anula ninguna función).
 *
 * CSS: image-rendering pixelated para que el upscale sea nítido
 * (nearest-neighbor) y fondo negro del body para el letterbox.
 */
(function() {
  'use strict';
  if (document.getElementById('mvforge-resolution-style')) {
    return; // idempotente: el plugin puede reaplicarse
  }

  var style = document.createElement('style');
  style.id = 'mvforge-resolution-style';
  style.textContent =
    'body { background: #000; }' +
    'canvas { image-rendering: pixelated;' +
    ' image-rendering: crisp-edges; }';
  document.head.appendChild(style);

  // Los plugins MV cargan DESPUÉS de los CoreScripts, así que Graphics ya
  // existe aquí; la envoltura entra en juego luego, en Graphics.initialize
  // (llamado por SceneManager.run desde js/main.js).
  if (window.Graphics && typeof Graphics._defaultStretchMode === 'function') {
    Graphics._defaultStretchMode = function() {
      return true; // paridad NW.js: el juego escala a la ventana
    };
  }

  // Defensa: si este código corrige tras Graphics.initialize (orden de carga
  // atípico), activa el modo sin esperar al próximo arranque del motor.
  if (window.Graphics && Graphics._canvas &&
      typeof Graphics._updateAllElements === 'function' &&
      Graphics._stretchEnabled !== true) {
    Graphics._stretchEnabled = true;
    Graphics._updateRealScale();
    Graphics._updateAllElements();
  }
})();
