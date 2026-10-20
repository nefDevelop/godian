# Desplegar en Cloudflare Pages

Guía paso a paso para publicar el sitio en Cloudflare Pages, con integración Git
o subida directa de `dist/`.

[Volver al índice](README.md) · [Admin remoto](admin-remoto.md) · [CORS en Gitea](gitea-cors.md)

## Cuándo usar esta vía

- Quieres una demo pública con URL `*.pages.dev` y despliegues automáticos.
- Quieres usar el proxy del admin remoto: el repo ya incluye
  `functions/admin/api/[[path]].js` y Pages ejecuta Functions.
- No quieres mantener un servidor: el sitio es estático y va por CDN.

## Requisitos

- Cuenta de Cloudflare.
- Go >= 1.26 en local para construir y verificar antes de subir.
- Repositorio en GitHub/GitLab (para integración Git) o Node/npm para Wrangler
  (para subida directa).

## 1. Fija la URL pública

`site.url` se usa en el build para canonical, sitemap, feeds, `robots.txt` y
enlaces absolutos. Debe coincidir con la URL final.

```yaml
site:
  url: https://godian.pages.dev
```

El subdominio `pages.dev` lo determina el **nombre del proyecto** en Cloudflare:

- Proyecto `godian` → `https://godian.pages.dev`
- Proyecto `godian-site` → `https://godian-site.pages.dev`

Si usas otro nombre, actualiza `site.url` antes de compilar. Comprueba que el
`name` de `deploy/wrangler.toml`, el nombre del proyecto y `site.url` coinciden.

## 2. Verifica el build en local

```sh
make build
./bin/godian check -config site.yaml
./bin/godian build -config site.yaml
./bin/godian serve -config site.yaml   # http://localhost:4321
```

Comprueba `/`, `/blog/`, `/docs/`, `/about/`, `/rss.xml` y `/sitemap.xml` antes
de desplegar.

## 3. Opción A: integración Git (recomendada)

1. Copia la configuración a la raíz del repositorio:

   ```sh
   cp deploy/wrangler.toml wrangler.toml
   ```

2. Ajusta el nombre del proyecto:

   ```toml
   name = "godian"
   pages_build_output_dir = "dist"
   ```

   > En este archivo, Pages usa `pages_build_output_dir` (y la configuración de
   > Functions/bindings). El **comando de build se define en el dashboard**; el
   > bloque `[build]` no se aplica en la integración Git. Usa el comando del
   > apartado siguiente.

3. En Cloudflare: **Workers & Pages → Create → Pages → Connect to Git**.
   Selecciona el repositorio y configura:

   | Ajuste | Valor |
   |---|---|
   | Production branch | `main` |
   | Framework preset | `None` |
   | Build command | `GOFLAGS=-tags=nodynamic CGO_ENABLED=0 go build -o bin/godian ./cmd/godian && ./bin/godian build -config site.yaml` |
   | Build output directory | `dist` |
   | Root directory | vacío (raíz del repo) |

4. En **Settings → Environment variables**, añade para Production y Preview:

   ```text
   GO_VERSION=1.27.2
   ```

   Es obligatorio: la imagen v3 de Pages trae Go 1.24.3 por defecto y `go.mod`
   exige `go 1.26.0`. Sin esta variable el build falla.

5. Guarda y lanza el primer despliegue.

## 4. Opción B: subida directa con Wrangler

Útil para una demo rápida o si el build en Cloudflare falla por la versión de
Go. Construyes en local y subes HTML ya generado.

```sh
make build
./bin/godian check -config site.yaml
./bin/godian build -config site.yaml

npx wrangler login
npx wrangler pages deploy dist --project-name godian
```

Notas:

- Ejecuta el comando desde la **raíz del repo** para que Wrangler incluya
  `functions/`. La opción de arrastrar y soltar del dashboard **no** compila
  Functions.
- Un proyecto creado con subida directa **no se puede convertir** después a
  integración Git; si quieres ambas cosas, crea otro proyecto.
- Para previews: `npx wrangler pages deploy dist --project-name godian --branch=mi-rama`.

## 5. Dominio propio

1. En el proyecto: **Custom domains → Set up a custom domain**.
2. Si el dominio está en Cloudflare, el CNAME se crea solo. Si no, apunta un
   CNAME al proyecto `*.pages.dev`.
3. Actualiza `site.url` al dominio final y vuelve a construir y desplegar.

Los enlaces absolutos se generan en el build: cambiar el dominio en el
dashboard sin reconstruir deja canonical, sitemap y feeds apuntando a la URL
anterior.

## 6. Verificación

- `/`, `/blog/`, `/docs/` y `/about/` cargan.
- CSS/JS con fingerprint resuelven sin 404 en la consola.
- `/rss.xml`, `/atom.xml`, `/feed.json` y `/sitemap.xml` usan la URL correcta.
- `robots.txt` apunta al sitemap correcto.
- `/admin/` devuelve 404 si no activaste el admin remoto (comportamiento normal).
- En un preview, recuerda que `site.url` sigue siendo la URL de producción.

## 7. Problemas típicos

| Síntoma | Causa | Solución |
|---|---|---|
| `go.mod requires go >= 1.26.0` | Imagen con Go antiguo | `GO_VERSION=1.27.2` en el proyecto |
| Enlaces a `godian.pages.dev` con otro dominio | `site.url` desactualizado | Corregir y reconstruir |
| Assets 404 en subruta | `base_path` mal derivado | Usar la URL completa en `site.url` |
| El admin da 404 | `admin.mode` no es `remote` | Activar admin remoto y desplegar Functions |
| Functions no se ejecutan | Subida por arrastrar-y-soltar | Usar Wrangler desde la raíz o integración Git |
| Build agotado por tiempo | Optimización de imágenes/AVIF | Desactivar AVIF o preconstruir y subir `dist/` |

## Admin

Por defecto el admin solo existe en `godian serve` (loopback). Para publicarlo
en `/admin/` con el proxy same-origin:

1. Activa `admin.mode: remote` en `site.yaml`.
2. Configura `GIT_PROVIDER`, `GIT_BASE_URL`, `GIT_OWNER` y `GIT_REPO` en Pages.
3. Protege `/admin/*` con Cloudflare Access.

Detalle completo en [`admin-remoto.md`](admin-remoto.md).
