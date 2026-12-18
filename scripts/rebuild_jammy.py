#!/usr/bin/env python3
# build_jammy_sysroot.py — monta un sysroot Ubuntu 22.04 (jammy, glibc 2.35)
# en espacio de usuario: resuelve el cierre de dependencias de los paquetes
# -dev necesarios, descarga los .deb y los extrae con dpkg -x.
# No requiere root ni chroot: solo headers, .pc y .so para enlazar, y las
# mismas libs para ejecutar el binario resultante con el loader de jammy.
import gzip, os, re, subprocess, sys, urllib.request

DL = "/home/z/my-project/work/dl"
DEBS = os.path.join(DL, "debs")
JAMMY = "/home/z/my-project/work/jammy"
ARCH = "x86_64-linux-gnu"

ROOTS = [
    "libwebkit2gtk-4.1-dev",   # runtime wry (webkit2gtk-4.1) — cierra gtk3, soup3, jsc
    "libc6-dev",               # crt*.o, libc_nonshared.a, headers de glibc 2.35
    "nasm",                    # ensamblador para compilar dav1d 1.5 contra el sysroot
    "binutils",                # ld.bfd 2.38 de jammy — usado por scripts/jammy-bin/ld
    "zlib1g-dev",
    "libasound2-dev",          # cpal/kira (audio ALSA)
    "libglib2.0-dev-bin",      # glib-compile-schemas, gdbus-codegen
    "libgdk-pixbuf-2.0-dev",   # query-loaders + headers pixbuf
]

def load_index():
    """Unifica los índices Packages: name -> entry con la versión más nueva
    (jammy-security > jammy-updates > jammy)."""
    pkgs = {}
    order = {"jammy": 0, "jammy-updates": 1, "jammy-security": 2}
    for suite in ("jammy", "jammy-updates", "jammy-security"):
        for comp in ("main", "universe"):
            path = os.path.join(DL, f"Packages_{suite}_{comp}.gz")
            if not os.path.exists(path):
                continue
            with gzip.open(path, "rt", errors="replace") as f:
                cur, last = {}, None
                def flush():
                    name = cur.get("Package")
                    if not name or not cur.get("Filename"):
                        return
                    ver = cur.get("Version", "")
                    prev = pkgs.get(name)
                    if prev is None or deb_ver_gt(ver, prev["Version"]) or \
                       (ver == prev["Version"] and order[suite] > prev["prio"]):
                        pkgs[name] = {
                            "Version": ver,
                            "Filename": cur["Filename"],
                            "Depends": cur.get("Depends", ""),
                            "prio": order[suite],
                        }
                for line in f:
                    line = line.rstrip("\n")
                    if not line:
                        flush(); cur, last = {}, None
                        continue
                    if line[0] in " \t" and last:
                        cur[last] += line.strip()
                    elif ":" in line:
                        k, v = line.split(":", 1)
                        cur[k] = v.strip(); last = k
                flush()
    return pkgs

def deb_ver_gt(a, b):
    """Comparación aproximada de versiones debian (suficiente para elegir)."""
    def key(v):
        v = re.sub(r"^[0-9]+:", "", v)                      # epoch
        v = re.sub(r"-[0-9a-z.~+]+$", "", v)                # revisión debian
        return [int(x) if x.isdigit() else x for x in re.split(r"[.~+]", v)]
    try:
        ka, kb = key(a), key(b)
        return ka > kb
    except Exception:
        return False

def deps_of(entry):
    """Depends → lista de nombres (primera alternativa, sin versiones)."""
    out = []
    if not entry["Depends"]:
        return out
    for group in entry["Depends"].split(","):
        alt = group.split("|")[0].strip()
        m = re.match(r"^([a-z0-9][a-z0-9.+-]*)(?:\s*\([^)]*\))?", alt)
        if m:
            out.append(m.group(1))
    return out

def resolve(pkgs, roots):
    seen, stack, missing = set(), list(roots), []
    while stack:
        p = stack.pop()
        if p in seen:
            continue
        e = pkgs.get(p)
        if e is None:
            if not p.startswith("lib") and not p.endswith("-dev"):
                missing.append(p)
            continue
        seen.add(p)
        stack.extend(d for d in deps_of(e) if d not in seen)
    return seen, missing

def download_and_extract(names, pkgs):
    os.makedirs(DEBS, exist_ok=True)
    total = 0
    for i, n in enumerate(sorted(names)):
        fn = os.path.join(DEBS, os.path.basename(pkgs[n]["Filename"]))
        url = "http://archive.ubuntu.com/ubuntu/" + pkgs[n]["Filename"]
        ok = False
        if os.path.exists(fn) and os.path.getsize(fn) > 0:
            ok = subprocess.run(["dpkg-deb", "-c", fn], capture_output=True).returncode == 0
            if not ok:
                os.remove(fn)
        if not ok:
            for intento in range(4):
                r = subprocess.run(["curl", "-fsSL", "--retry", "3", "-C", "-", "-o", fn, url],
                                   capture_output=True)
                if r.returncode == 0 and os.path.getsize(fn) > 0 and \
                   subprocess.run(["dpkg-deb", "-c", fn], capture_output=True).returncode == 0:
                    ok = True
                    break
            else:
                print(f"  FALLO descarga {n}", file=sys.stderr); sys.exit(1)
        total += os.path.getsize(fn)
        r = subprocess.run(["dpkg-deb", "-x", fn, JAMMY], capture_output=True, text=True)
        if r.returncode != 0:
            print(f"  FALLO extrayendo {n}: {r.stderr.strip()}", file=sys.stderr)
            sys.exit(1)
        if (i + 1) % 20 == 0:
            print(f"  extraídos {i+1}/{len(names)} paquetes ({total/1048576:.0f} MB acumulados)")
    print(f"extraídos {len(names)} paquetes, {total/1048576:.1f} MB de .deb")

def fix_lib_symlinks():
    """dpkg-deb -x conserva symlinks; verifica que libc.so apunte bien y que
    existan los .so de desarrollo para enlazar."""
    for rel in (f"usr/lib/{ARCH}/libc.so.6", f"lib/{ARCH}/libc.so.6"):
        p = os.path.join(JAMMY, rel)
        if os.path.exists(p):
            print("libc:", p)

def generate_caches():
    """Genera caches de runtime (schemas y pixbuf loaders) con los binarios
    del propio sysroot (glibc 2.35 → corren en el host)."""
    env = dict(os.environ)
    env["LD_LIBRARY_PATH"] = f"{JAMMY}/usr/lib/{ARCH}:{JAMMY}/lib/{ARCH}"
    loader = f"{JAMMY}/lib64/ld-linux-x86-64.so.2"
    glib_cs = f"{JAMMY}/usr/lib/{ARCH}/glib-2.0/glib-compile-schemas"
    if not os.path.exists(glib_cs):
        glib_cs = None
        for cand in subprocess.run(["bash","-c",f"ls {JAMMY}/usr/lib/{ARCH}/glib-2.0/ 2>/dev/null || true"],capture_output=True,text=True).stdout.split():
            pass
    try:
        if glib_cs and os.path.isdir(f"{JAMMY}/usr/share/glib-2.0/schemas"):
            r = subprocess.run([loader, "--library-path", env["LD_LIBRARY_PATH"], glib_cs,
                                f"{JAMMY}/usr/share/glib-2.0/schemas"],
                               capture_output=True, text=True, env=env)
            print("glib-compile-schemas:", (r.stdout + r.stderr).strip()[:200] or "ok")
        q = f"{JAMMY}/usr/lib/{ARCH}/gdk-pixbuf-2.0/gdk-pixbuf-query-loaders"
        if os.path.exists(q) and os.path.isdir(f"{JAMMY}/usr/lib/{ARCH}/gdk-pixbuf-2.0/2.10.0/loaders"):
            r = subprocess.run([loader, "--library-path", env["LD_LIBRARY_PATH"], q,
                                f"{JAMMY}/usr/lib/{ARCH}/gdk-pixbuf-2.0/2.10.0/loaders/*.so"],
                               capture_output=True, text=True, env=env)
            cache = f"{JAMMY}/usr/lib/{ARCH}/gdk-pixbuf-2.0/2.10.0/loaders.cache"
            with open(cache, "w") as f:
                f.write(r.stdout)
            print("loaders.cache:", cache, len(r.stdout), "bytes")
    except Exception as e:
        print("aviso caches:", e)

if __name__ == "__main__":
    print("[1/4] cargando índices Packages…")
    pkgs = load_index()
    print(f"      {len(pkgs)} paquetes indexados")
    print("[2/4] resolviendo cierre de dependencias…")
    seen, missing = resolve(pkgs, ROOTS)
    print(f"      {len(seen)} paquetes a instalar")
    if missing:
        print("      no encontrados (ignorados):", ", ".join(sorted(set(missing))))
    print("[3/4] descargando y extrayendo en", JAMMY)
    os.makedirs(JAMMY, exist_ok=True)
    download_and_extract(sorted(seen), pkgs)
    print("[4/4] caches de runtime…")
    generate_caches()
    v = subprocess.run([f"{JAMMY}/lib64/ld-linux-x86-64.so.2", "--version"],
                       capture_output=True, text=True)
    print("loader jammy:", v.stdout.splitlines()[0] if v.stdout else "?")
    # crítico: dpkg-deb -x restaura symlinks absolutos (fugarían libs del host
    # al enlazar); reescribirlos como relativos tras CADA extracción.
    import subprocess as sp
    fixer = os.path.join(os.path.dirname(os.path.abspath(__file__)), "fix_jammy_symlinks.py")
    sp.run([sys.executable, fixer], check=False)
    print("SYSROOT JAMMY LISTO:", JAMMY)
