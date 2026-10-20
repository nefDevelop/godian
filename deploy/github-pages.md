# Desplegar en GitHub Pages

Guía paso a paso para publicar el sitio con el workflow incluido en
`.github/workflows/pages.yml`.

[Volver al índice](README.md) · [Admin remoto](admin-remoto.md) · [CORS en Gitea](gitea-cors.md)

## Cuándo usar esta vía

- El repositorio ya está en GitHub y quieres una demo sin salir de GitHub.
- No necesitas Functions: GitHub Pages es estático puro.
- Aceptas que el despliegue es manual (el workflow se lanza a mano) o vas a
  cambiarlo a push.

## Requisitos

- Repositorio en GitHub.
- GitHub Pages disponible para el repositorio (en repos privados depende del
  plan).
- Permisos de administración para activar Pages.

## 1. Fija la URL pública

Edita `site.yaml` **antes** de ejecutar el workflow. Si no, el sitio se genera
con los enlaces de Cloudflare (`https://godian.pages.dev`).

**Project page** (recomendado para una demo):

```yaml
site:
  url: https://usuario.github.io/godian
```

Godian deriva `base_path: /godian` y prefija enlaces internos, assets, feeds,
sitemap y búsqueda.

**User/Organization page** (raíz del dominio):

```yaml
site:
  url: https://usuario.github.io
```

En raíz no hace falta `base_path`.

## 2. Verifica el build en local

```sh
make build
./bin/godian check -config site.yaml
./bin/godian build -config site.yaml
./bin/godian serve -config site.yaml
```

Si la URL es de subruta, comprueba que los enlaces internos llevan `/godian/`.
El servidor local sirve en raíz; para probar la subruta de verdad, publica o
usa un proxy local.

## 3. Activa GitHub Pages

1. En el repositorio: **Settings → Pages**.
2. En **Build and deployment → Source**, elige **GitHub Actions**.
3. No selecciones una rama `gh-pages` ni el tema Jekyll: el workflow sube un
   artefacto con `dist/`.

El workflow ya declara los permisos necesarios:

```yaml
permissions:
  contents: read
  pages: write
  id-token: write
```

## 4. Ejecuta el despliegue

El workflow es manual:

1. Ve a **Actions → Deploy to GitHub Pages**.
2. Pulsa **Run workflow** y elige `main`.
3. Espera a los jobs `build` y `deploy`.
4. La URL aparece en el entorno `github-pages`.

El job de build usa Go 1.27.2 vía `actions/setup-go`, compila godian y ejecuta:

```sh
./bin/godian build -config site.yaml
```

## 5. Despliegue automático (opcional)

Si quieres publicar en cada push, cambia el disparador del workflow:

```yaml
on:
  push:
    branches: [main]
  workflow_dispatch:
```

Si el sitio canónico sigue siendo Cloudflare, mantén el disparador manual para
no generar dos despliegues con URLs distintas.

## 6. Dominio propio

1. En **Settings → Pages → Custom domain**, escribe el dominio.
2. Configura el DNS que GitHub indique (CNAME para subdominios, registros A/AAAA
   para el ápice).
3. Actualiza `site.url` al dominio final y vuelve a desplegar.

No añadas un `CNAME` dentro de `dist/`: el build limpia la salida y no genera
ese archivo. El dominio se gestiona en la configuración de Pages.

## 7. Verificación

- `/`, `/blog/`, `/docs/` y `/about/` cargan.
- En project page, los enlaces internos llevan `/godian/` y los assets no dan 404.
- `/404.html` se sirve para rutas inexistentes.
- `/rss.xml` y `/sitemap.xml` usan `https://usuario.github.io/godian`.
- No hay peticiones a `godian.pages.dev`.

## 8. Problemas típicos

| Síntoma | Causa | Solución |
|---|---|---|
| El workflow falla en `deploy` | Pages no está en "GitHub Actions" | Settings → Pages → Source |
| Todo apunta a Cloudflare | `site.url` sin cambiar | Editar y volver a ejecutar |
| Assets 404 en project page | Falta la subruta | Usar `https://usuario.github.io/godian` en `site.url` |
| 404 en la raíz | Se publicó como project page | Abrir `/godian/`, no `/` |
| `Resource not accessible by integration` | Permisos del workflow | Mantener `pages: write` e `id-token: write` |
| El workflow no aparece | No está en la rama por defecto | Ejecutarlo desde `main` |

## Admin

GitHub Pages no ejecuta `functions/`, así que el proxy de Cloudflare no sirve.
Opciones:

1. `admin.mode: remote` con `api_mode: direct` y CORS en Gitea/GitHub.
2. Mantener el admin nativo local con `godian serve` y acceder por VPN/SSH.
3. Usar un proxy en otro host y apuntar `api_base` a él.

Detalle en [`admin-remoto.md`](admin-remoto.md) y [`gitea-cors.md`](gitea-cors.md).
