# Desplegar en Netlify

Guía paso a paso para publicar el sitio en Netlify con el archivo
`deploy/netlify.toml`.

[Volver al índice](README.md) · [Admin remoto](admin-remoto.md) · [CORS en Gitea](gitea-cors.md)

## Cuándo usar esta vía

- Quieres una demo con despliegues automáticos desde Git.
- Te interesa el flujo de deploy previews por pull request.
- No necesitas Functions para el admin (o vas a portar el proxy).

## Requisitos

- Cuenta de Netlify.
- Repositorio en GitHub, GitLab o Bitbucket.
- Go >= 1.26 en local para verificar antes de subir.

## 1. Fija la URL pública

Netlify asigna un subdominio `*.netlify.app` al crear el sitio. Puedes cambiarlo
o usar un dominio propio, pero `site.url` debe reflejar la URL final:

```yaml
site:
  url: https://tu-sitio.netlify.app
```

Si no lo actualizas, canonical, sitemap, feeds y `robots.txt` apuntarán a
`https://godian.pages.dev`.

## 2. Verifica el build en local

```sh
make build
./bin/godian check -config site.yaml
./bin/godian build -config site.yaml
./bin/godian serve -config site.yaml
```

## 3. Configura Netlify

1. Copia la configuración a la raíz del repositorio:

   ```sh
   cp deploy/netlify.toml netlify.toml
   ```

2. Revisa la versión de Go. La plantilla fija `1.26`; se recomienda `1.27.4`
   (corrige vulnerabilidades de la stdlib):

   ```toml
   [build.environment]
   GO_VERSION = "1.27.4"
   ```

3. En Netlify: **Add new site → Import an existing project**, elige el
   repositorio y deja que lea `netlify.toml`.

   | Ajuste | Valor |
   |---|---|
   | Base directory | vacío (raíz del repo) |
   | Build command | `GOFLAGS=-tags=nodynamic CGO_ENABLED=0 go build -o bin/godian ./cmd/godian && ./bin/godian build -config site.yaml` |
   | Publish directory | `dist` |

4. Lanza el primer deploy.

Netlify incluye Go en su imagen de build. La versión se puede fijar con
`GO_VERSION` o con un archivo `.go-version` en la raíz; el archivo tiene
precedencia sobre la variable.

## 4. Subida directa con la CLI

Para publicar sin que Netlify compile (por ejemplo, si la versión de Go de la
imagen no te sirve):

```sh
make build
./bin/godian check -config site.yaml
./bin/godian build -config site.yaml

npx netlify-cli login
npx netlify-cli deploy --prod --dir=dist
```

La primera vez, la CLI pide enlazar o crear el sitio. `--dir=dist` sube el
contenido ya generado y omite el build remoto.

## 5. Dominio propio

1. **Domain management → Add a domain**.
2. Configura el DNS que Netlify indique.
3. Actualiza `site.url` y vuelve a desplegar.

Con el admin remoto activo, godian genera `dist/_headers` con
`X-Frame-Options: DENY` para `/admin/*`; Netlify lo sirve. GitHub Pages ignora
ese archivo.

## 6. Verificación

- `/`, `/blog/`, `/docs/` y `/about/` cargan.
- CSS/JS con fingerprint resuelven sin 404.
- `/rss.xml`, `/feed.json` y `/sitemap.xml` usan la URL de Netlify.
- `robots.txt` apunta al sitemap correcto.
- Los deploy previews son visuales: `site.url` sigue siendo producción.

## 7. Problemas típicos

| Síntoma | Causa | Solución |
|---|---|---|
| `go.mod requires go >= 1.26.0` | `GO_VERSION` antiguo | Subir a `1.27.4` |
| `bin/godian: not found` | Fallo del build de Go | Revisar logs; el comando encadena build y generación |
| Publica una página en blanco | Publish directory incorrecto | `dist` |
| Enlaces a Cloudflare | `site.url` sin cambiar | Editar y redesplegar |
| El admin no guarda | No hay proxy de Functions | Usar `api_mode: direct` + CORS o portar la Function |
| Build lento | Optimización de imágenes | Desactivar AVIF o preconstruir `dist/` |

## Admin

`functions/` es específico de Cloudflare Pages; Netlify no lo ejecuta tal cual.
Opciones:

1. Portar `functions/admin/api/[[path]].js` a una Netlify Function.
2. `admin.mode: remote` con `api_mode: direct` y CORS en el proveedor Git.
3. Mantener el admin local con `godian serve`.

Detalle en [`admin-remoto.md`](admin-remoto.md) y [`gitea-cors.md`](gitea-cors.md).
