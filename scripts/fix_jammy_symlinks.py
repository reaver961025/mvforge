#!/usr/bin/env python3
# fix_jammy_symlinks.py — reescribe symlinks absolutos del sysroot jammy como
# relativos para que el sysroot sea autocontenido (no fuga libs del host).
import os, sys

JAMMY = "/home/z/my-project/work/jammy"

def relpath_from(link_dir, target_abs):
    """Ruta relativa desde link_dir hasta target_abs (ambos bajo JAMMY)."""
    return os.path.relpath(target_abs, link_dir)

fixed, kept, missing = [], [], []
for root, dirs, files in os.walk(JAMMY, followlinks=False):
    for f in files + dirs:
        p = os.path.join(root, f)
        if os.path.islink(p):
            t = os.readlink(p)
            if t.startswith("/"):
                # destino interpretado dentro del sysroot
                inroot = os.path.join(JAMMY, t.lstrip("/"))
                if os.path.lexists(inroot):
                    newt = relpath_from(os.path.dirname(p), inroot)
                    os.unlink(p)
                    os.symlink(newt, p)
                    fixed.append((os.path.relpath(p, JAMMY), t, newt))
                else:
                    missing.append((os.path.relpath(p, JAMMY), t))
            else:
                kept.append(p)

print(f"relativos ya existentes: {len(kept)}")
print(f"absolutos reescritos:    {len(fixed)}")
for rel, old, new in fixed:
    print(f"  {rel}: {old} -> {new}")
print(f"absolutos sin destino en el sysroot (dejados): {len(missing)}")
for rel, t in missing:
    print(f"  {rel} -> {t}")

# verificación del loader
ldr = os.path.join(JAMMY, "lib64/ld-linux-x86-64.so.2")
print("lib64 loader ->", os.readlink(ldr))
real = os.path.realpath(os.path.join(JAMMY, "usr/lib/x86_64-linux-gnu/ld-linux-x86-64.so.2"))
print("usr loader real:", real)
r = os.popen(f'"{real}" --version 2>&1 | head -1').read().strip()
print("versión:", r)
