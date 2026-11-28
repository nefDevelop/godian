# Desplegar en Vercel

Guía paso a paso para publicar el sitio en Vercel con `deploy/vercel.json`.

[Volver al índice](README.md) · [Admin remoto](admin-remoto.md) · [CORS en Gitea](gitea-cors.md)

## Cuándo usar esta vía

- Quieres una demo con despliegues automáticos y previews por rama.
- Prefieres la plataforma de Vercel para el sitio estático.
- No necesitas el proxy de admin de Cloudflare.

## Requisitos

- Cuenta de Vercel.
- Repositorio en GitHub, GitLab o Bitbucket.
- Go >= 1.26 en local para verificar antes de subir.

## 1. Fija la URL pública

Vercel asigna `<proyecto>.vercel.app` al crear el proyecto. Ajusta `site.url`:

```yaml
site:
  url: https://tu-proyecto.vercel.app
```

Si no lo actualizas, canonical, sitemap, feeds y `robots.txt` seguirán
apuntando a `https://godian.pages.dev`.

## 2. Verifica el build en local

```sh
make build
./bin/godian check -config site.yaml
./bin/godian build -config site.yaml
./bin/godian serve -config site.yaml
```

## 3. Configura Vercel

1. Copia la configuración a la raíz del repositorio:

   ```sh
   cp deploy/vercel.json vercel.json
   ```

2. En Vercel: **Add New → Project**, importa el repositorio y configura:

   | Ajuste | Valor |
   |---|---|
   | Framework Preset | `Other` |
   | Root Directory | vacío (raíz del repo) |
   | Build Command | el de `vercel.json` |
   | Output Directory | `dist` |
   | Install Command | vacío (no hay dependencias Node) |

3. Lanza el primer deploy.

Vercel lee la versión de Go de `go.mod` (`go 1.26.0`) y descarga el toolchain en
el primer build. No hace falta `GO_VERSION`; si añades un `toolchain` en
`go.mod`, Vercel usa ese.

## 4. Subida con la CLI

**Build remoto** (Vercel compila, igual que la integración Git):

```sh
npx vercel --prod
```

**Build local y subida prebuilt** (útil si quieres controlar la versión de Go):

```sh
npx vercel link
npx vercel pull --yes --environment=production
npx vercel build --prod
npx vercel deploy --prebuilt --prod
```

`vercel build` ejecuta el `buildCommand` de `vercel.json` con el Go de tu
máquina y genera `.vercel/output`; `deploy --prebuilt` sube ese resultado.
Verifica antes con `make build && ./bin/godian build` si quieres aislar el
problema, pero no regeneres `dist/` después de `vercel build`.

## 5. Dominio propio

1. **Settings → Domains → Add**.
2. Configura el DNS indicado por Vercel.
3. Actualiza `site.url` y vuelve a desplegar.

Godian genera rutas como `/blog/index.html`; Vercel las sirve con y sin barra
final. No necesitas `cleanUrls` ni `trailingSlash`.

## 6. Verificación

- `/`, `/blog/`, `/docs/` y `/about/` cargan.
- CSS/JS con fingerprint resuelven sin 404.
- `/rss.xml`, `/feed.json` y `/sitemap.xml` usan la URL de Vercel.
- `robots.txt` apunta al sitemap correcto.
- Los previews de rama son visuales: `site.url` sigue siendo producción.

## 7. Problemas típicos

| Síntoma | Causa | Solución |
|---|---|---|
| `No Output Directory named "dist"` | Build no generó `dist/` | Revisar build command y logs |
| `go.mod requires go >= 1.26.0` | Toolchain no detectado | Añadir `toolchain go1.27.4` o usar build local |
| Detecta un framework incorrecto | Preset automático | Framework Preset `Other` |
| Enlaces a Cloudflare | `site.url` sin cambiar | Editar y redesplegar |
| El admin no guarda | No hay proxy de Functions | `api_mode: direct` + CORS o portar la Function |
| Build lento | Optimización de imágenes | Desactivar AVIF o preconstruir `dist/` |

## Admin

Vercel no ejecuta el `functions/` de Cloudflare Pages. Opciones:

1. Portar `functions/admin/api/[[path]].js` a una Vercel Function.
2. `admin.mode: remote` con `api_mode: direct` y CORS en el proveedor Git.
3. Mantener el admin local con `godian serve`.

Detalle en [`admin-remoto.md`](admin-remoto.md) y [`gitea-cors.md`](gitea-cors.md).
