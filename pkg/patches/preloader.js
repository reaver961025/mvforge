/* MVForgePreloader.js — parche mvforge: precarga agresiva de gráficos
 * (patch v1.0.0). Lee img/mvforge_manifest.json (generado por mvforge con
 * las imágenes que sobreviven a la poda) y precarga los bitmaps en segundo
 * plano de uno en uno, para que al entrar en escena salgan de la caché de
 * ImageManager en vez de provocar tirones.
 *
 * Notas de compatibilidad:
 *   - Usa el patrón estándar de alias de Scene_Boot, no reemplaza nada del
 *     motor y convive con otros plugins que hagan lo mismo.
 *   - Pensado para proyectos sin cifrar (mvforge no cifra); con
 *     Decrypter activo y archivos cifrados las precargas fallarán en
 *     silencio y el juego funcionará igual que sin el parche.
 *   - Preload = memoria: los bitmaps quedan en la caché de ImageManager.
 */
(function() {
  'use strict';

  var MANIFEST_URL = 'img/mvforge_manifest.json';
  var queue = [];
  var pumping = false;
  var started = false;

  function pump() {
    if (pumping) {
      return;
    }
    pumping = true;
    function next() {
      if (queue.length === 0) {
        pumping = false;
        return;
      }
      var item = queue.shift();
      try {
        ImageManager.loadBitmap('img/' + item[0] + '/', item[1], 0, true);
      } catch (e) {
        // una precarga fallida nunca debe romper el arranque
      }
      requestAnimationFrame(next);
    }
    requestAnimationFrame(next);
  }

  function startWith(manifest) {
    Object.keys(manifest).forEach(function(folder) {
      var names = manifest[folder] || [];
      for (var i = 0; i < names.length; i++) {
        queue.push([folder, names[i]]);
      }
    });
    pump();
  }

  function loadManifest() {
    var xhr = new XMLHttpRequest();
    xhr.open('GET', MANIFEST_URL);
    xhr.overrideMimeType('application/json');
    xhr.onload = function() {
      if (xhr.status < 400) {
        try {
          startWith(JSON.parse(xhr.responseText));
        } catch (e) {
          // manifiesto corrupto: precarga omitida
        }
      }
    };
    xhr.onerror = function() {
      // sin manifiesto: precarga omitida
    };
    xhr.send();
  }

  var _Scene_Boot_start = Scene_Boot.prototype.start;
  Scene_Boot.prototype.start = function() {
    _Scene_Boot_start.call(this);
    if (!started) {
      started = true;
      loadManifest();
    }
  };
})();
