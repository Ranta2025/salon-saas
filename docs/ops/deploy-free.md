# Despliegue de demostración a 0 USD

Runbook para publicar el sistema sin gastar un dólar y sin pedir tarjeta.
La demo corre en tres proveedores porque **ninguno cubre las tres piezas gratis**.

| Pieza | Proveedor | Por qué ese |
|---|---|---|
| Postgres 16 | [Neon](https://neon.com) | Free sin tarjeta y **sin pausa por inactividad** (Supabase pausa a la semana) |
| API Go (Docker) | [Render](https://render.com) | Único free tier que corre un `Dockerfile` arbitrario sin tarjeta |
| SPA React | [Cloudflare Pages](https://pages.cloudflare.com) | Ancho de banda ilimitado, sin expiración, y Cloudflare es alcanzable desde Cuba |

**No** se usa el Postgres de Render: su free tier expira a los 30 días.

## Aviso que importa más que el precio

Varios proveedores yanquis corren sobre AWS o Google, y esas redes **bloquean IPs
de Cuba**: la app puede responder perfecto desde fuera y no abrir desde la isla.
Railway lo dice en su propio foro; Vercel admite lo mismo. No es un problema del
free tier, es de la red de abajo. Plan B: además del deploy, grabar un video
corto del recorrido y dejarlo en el README, así el portfolio se ve sin depender
de la red.

## Paso 0 — antes de desplegar

La suite tiene que estar verde: `make test` (68 paquetes, 0 fallos).
Render despliega la rama que le indiques; mergeá la rama de trabajo a `main`
primero o apuntá el servicio a la rama que quieras publicar.

## Paso 1 — Neon (la base)

1. Crear proyecto en Neon. **Neon ya no ofrece 16 por defecto**: crea en
   PostgreSQL 18. Las migraciones del proyecto corren sin cambios, pero si
   necesitás paridad exacta con el compose local (16), elegí la versión al
   crear el proyecto.
2. Copiar el connection string. **Tiene que llevar `sslmode=require`**: Neon
   rechaza conexiones sin TLS y `sslmode=disable` (el default del compose local)
   no conecta. Es el error número uno de este paso.
3. Guardarlo: es el `DATABASE_URL` del paso 2.

Las migraciones **no se corren a mano**: `cmd/api` las aplica al arrancar
(`backend/cmd/api/main.go`, `pgstore.Migrate`). El Dockerfile copia `migrations/`
a `/migrations`.

## Paso 2 — Render (la API)

1. New → Blueprint → conectar el repo. Render lee `render.yaml` de la raíz.
2. Completar las variables marcadas `sync: false`:

   | Variable | Valor |
   |---|---|
   | `DATABASE_URL` | el de Neon, con `sslmode=require` |
   | `CORS_ORIGINS` | la URL de Pages, sin barra final. **Ojo: el proyecto no queda en `https://<nombre>.pages.dev`** — Pages le agrega un sufijo propio (`https://salon-saas-5p9.pages.dev`). Copiala del output de `wrangler pages project create`, no la deduzcas del nombre. |
   | `APP_URL` | la misma URL de Pages (base de los enlaces de un solo uso) |
   | `TRUSTED_PROXIES` | los rangos de Render, para que el rate limit no vea la IP del proxy como cliente |

   `JWT_SECRET` y `PAYMENT_SIM_SECRET` los genera Render solo.

   **`PAYMENT_SIM_SECRET` no es opcional si vas a sembrar la demo**: sin él el
   servidor responde `409 El cobro de senas no esta disponible` y el seed muere
   en el paso de turnos, dejando el salón sin agenda. Y ojo: `render services
   update` **no acepta variables**, así que si falta hay que recrear el servicio
   (`render services create` con todos los `--env-var`) — y eso cambia la URL,
   así que hay que recompilar la SPA.
3. Health check: `/health` (ya está en el `HEALTHCHECK` del Dockerfile).

## Paso 3 — Datos de demo

**No se puede sembrar desde Cuba.** El ISP corta la salida al puerto **5432**
con `connection reset by peer` en el handshake TLS, y no es por la región: pasa
igual contra `aws-us-east-1` y contra `aws-eu-central-1`. Verificado con un
cliente `pgx` real, por IPv4 y por IPv6.

La API sí llega a Neon (corre dentro de AWS), así que el seed tiene que correr
del lado de Render o de otra red que sí salga al 5432. Lo que **no** funciona,
probado una por una:

- `render jobs create` → `new paid services not allowed` (plan free).
- `--start-command` → `only supported for native runtimes` (runtime Docker).
- `--pre-deploy-command` → se acepta, pero **no sirve**: el seed no solo escribe
a la base, también llama a la API por HTTP, y en el pre-deploy la API todavía no
está escuchando.
- `render ssh` → exige llave registrada y host key.

Lo que sí funciona es **GitHub Actions** (`.github/workflows/seed-demo.yml`): el
runner de GitHub llega al 5432 y a la API pública, es gratis y no pide cuentas
nuevas.

```bash
gh secret set DEMO_DATABASE_URL < neon-connection-string.txt
gh workflow run seed-demo.yml --ref <rama> -f api_url=https://<api>.onrender.com
```

El seed exige **dos seguros explícitos**: `SEED_DEMO=true` (sin eso no hace nada,
es el freno para que nunca escriba en producción) y `SEED_FORCE=true` (permite
una base que no es local). Los dos van en el workflow.

Es **idempotente** (consulta `salons` por slug antes de escribir): re-ejecutarlo
no duplica datos y retoma desde donde falló.

Entrada al panel: `dueno@salon.local` / `SalonDemo2026!`. Slug público: `aurelia`.

## Paso 4 — Cloudflare Pages (la SPA)

El CLI nuevo de `wrangler` intenta delegar el proyecto a Cloudflare Workers y
**falla con Vite < 6.0.0** (`The version of Vite used in the project ("5.4.21")
cannot be automatically configured`). El proyecto usa Vite 5.4.21. La salida es
crear el proyecto una sola vez con `--force`, que lo deja en Cloudflare Pages
clásico:

```bash
wrangler pages project create salon-saas --production-branch main --force
```

Después de eso **no se vuelve a pasar `--force`**: el proyecto ya existe y los
comandos siguientes van directo a Pages.

Para publicar en producción hay que decirle la rama; si no, wrangler usa la rama
de git actual y crea un **preview** con URL propia (el sitio de producción queda
sin actualizar):

```bash
VITE_API_URL=https://<api>.onrender.com VITE_SALON_SLUG=aurelia npm run build
wrangler pages deploy dist --project-name salon-saas --branch main
```

1. Root directory: `frontend`.
2. Build command: `npm ci && npm run build`. Output: `dist`.
4. Variables de entorno del proyecto (las hornea Vite, no son secretas):

   | Variable | Valor |
   |---|---|
   | `VITE_API_URL` | la URL del servicio de Render, **sin barra final** |
   | `VITE_SALON_SLUG` | el slug del salón que sembraste (`aurelia`) |

   `VITE_API_PROXY_TARGET` es **solo para desarrollo local** (`vite dev`): no la
   cargues en producción.

## Paso 5 — Verificación

En orden, porque cada paso depende del anterior:

1. `curl -fsS https://<api>.onrender.com/health` → 200.
2. La landing pública carga y muestra servicios con precios.
3. Se puede reservar un turno y aparece en la agenda del salón.
4. El login del panel funciona (CORS bien configurado; si falla, mirá
   `CORS_ORIGINS`).
5. Un deploy nuevo de Pages sigue hablando con la API.

## Lo que esta demo NO hace

- **Correos apagados.** Render free bloquea 25/465/587, así que `SMTP_HOST` va
  vacío: la API arranca y loguea "email deshabilitado". Para tener correos hay
  que pasar a una API por HTTPS (Resend, Brevo) en vez de SMTP.
- **Fotos efímeras.** `MEDIA_DIR` vive en el filesystem del contenedor y se
  pierde en cada deploy. Para persistirlas: S3 o **Cloudflare R2** (compatible
  con S3, mismo proveedor que ya usás), cargando `S3_ENDPOINT`, `S3_BUCKET`,
  `S3_ACCESS_KEY`, `S3_SECRET_KEY`, `S3_USE_SSL`.
- **Latencia de arranque.** Render free duerme la instancia por inactividad: el
  primer request después de un rato tarda unos segundos. Un visitante lo nota;
  conviene decirlo en el README antes de que lo note solo.

## Redis y MinIO

No hacen falta y por eso no aparecen arriba:

- **Redis** no lo usa la API (cero referencias en `cmd/api`).
- **MinIO** es el reemplazo local de S3 para las fotos; en producción se usa el
  filesystem o R2 (ver arriba).
