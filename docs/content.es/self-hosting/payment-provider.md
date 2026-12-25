---
title: "Uso, planes y pagos (versión preliminar)"
weight: 100
slug: payment-provider
source_hash: 12dcccded15187600560aabf44481f37340b92e4dd4011473e200cc4d09e41ce
---
{{< toc >}}

Mide lo que usa cada organización, asigna a las organizaciones planes con límites y cobra los pagos a través de Stripe,
en un servidor autoalojado con [organizaciones](/docs/self-hosting/multi-tenancy/). Así es como factura
[procy.sh](https://procy.sh) (para ver sus planes, consulta [facturación y uso](/docs/hosted/billing-and-usage/)); un
servidor para tu propio equipo no lo necesita.

{{< hint type=caution title="Versión preliminar" >}}
Solo en [Postgres](/docs/self-hosting/postgres/). Cada parte está desactivada de forma predeterminada y se basa en la
anterior: `[metering]` cuenta el uso, `[billing]` (requiere `[metering]`) añade planes, límites y periodos mensuales, y
`[billing] provider = "stripe"` añade los pagos. Un servidor sin ellas no usa rutas, trabajos ni tablas de facturación.
{{< /hint >}}

Después de activar cualquiera de ellas, ejecuta
`rportd migrate --grant-to <application role> --grant-device-to <device role>` una vez más: los roles necesitan permisos
sobre las funciones a través de las que se escriben el uso y la facturación. Un proceso cuyo rol no los tenga se niega a
arrancar.

En un [clúster](/docs/self-hosting/postgres/#run-several-nodes), define `[metering]` y `[billing]` en todos los
procesos, incluidos los procesos de dispositivos: cuentan los bytes de los túneles y aplican los límites de
transferencia. Los trabajos en segundo plano se ejecutan en un nodo a la vez.

## Medición del uso {#usage-metering}

```toml
[metering]
  enabled = true
  flush_interval = "60s"          # cada cuánto escribe cada proceso sus recuentos (de 5 s a 30 min)
  # hourly_retention = "2160h"    # uso por hora y transferencia diaria por dispositivo, 90 días por defecto (mín. 10)
  # daily_retention = "18600h"    # uso diario y días-dispositivo, 25 meses de forma predeterminada (al menos hourly_retention)
```

Cada proceso cuenta por organización y hora UTC:

| Métrica | Qué |
| --- | --- |
| `tunnel_bytes_to_user`, `tunnel_bytes_to_device` | tráfico de túneles, en ambos sentidos (puerto, proxy HTTP, RDP/VNC, UDP) |
| `upload_bytes_to_devices` | los bytes que lee cada dispositivo de una subida (enviada a 100 dispositivos: se cuenta 100 veces) |
| `api_bytes_out` | las respuestas de la API a las solicitudes de la organización, websockets incluidos; no los archivos estáticos |
| `jobs_command`, `jobs_script`, `jobs_library` | los trabajos que inició un dispositivo (un trabajo para varios dispositivos cuenta una vez por dispositivo) |
| `device_seconds`, `devices_peak` | dispositivos conectados, muestreados cada 15 s: segundos-dispositivo por hora y el máximo a la vez |
| días-dispositivo | los dispositivos que tuvieron una sesión cada día UTC, una vez por dispositivo, independientemente de cuántos nodos lo vieran |
| `monitoring_rows` | las mediciones guardadas, contadas una vez al día |
| `stream_bytes_to_user` | la parte de `tunnel_bytes_to_user` que terminó en el servidor y continuó como `api_bytes_out` (más abajo) |
| `desktop_seconds` | escritorios remotos abiertos en el sitio web, grabados o no |
| `recording_terminal_seconds`, `recording_desktop_seconds` | tiempo grabado |
| `agent_calls` | llamadas a herramientas de agentes de IA que se ejecutaron |
| `recording_terminal_bytes`, `recording_desktop_bytes` | grabaciones guardadas, tomadas por el mantenimiento horario: el valor más alto del día |
| `shared_storage_bytes` | bytes guardados en el [almacenamiento de Procy](/docs/self-hosting/fine-tuning-the-server/#procy-storage), medidos cada hora: el valor más alto del día |
| `shared_storage_download_bytes`, `shared_storage_requests` | bytes descargados del almacenamiento de Procy y solicitudes, según los registros del bucket |

Cada proceso escribe sus recuentos cada `flush_interval`, con una clave única, así que los reintentos nunca cuentan dos
veces. Los procesos de dispositivos los envían a través de su bandeja de salida.

Los administradores ven el uso de su organización en la página **Uso**
(`GET /api/v1/usage?from&to&granularity=hour|day|month`); los operadores ven el de todas las organizaciones en la
consola (`GET /api/v1/operator/usage` y `/operator/organizations/{id}/usage`). Con la medición activada, cada túnel de
la API también muestra sus bytes hasta el momento.

Qué precisión tiene:

* Los bytes son bytes de carga útil: no se cuentan el encapsulado de TLS, websocket y SSH (un 5–10 %).
* Un proceso que muere pierde como máximo un intervalo de escritura de recuentos más lo que su bandeja de salida no envió. Las pérdidas solo cuentan de menos.
* `devices_peak` es el recuento más alto de un nodo, no del clúster; los días-dispositivo y `device_seconds` se suman correctamente entre nodos.
* Los bytes guardados se indican en bytes-mes: el valor más alto de cada día dividido entre los días de su mes, sumado.
  Un GiB guardado durante un mes entero es un GiB-mes, sea cual sea el valor más alto del mes. Un día en que no se
  ejecutó el mantenimiento cuenta como nada guardado.
* Un nodo 0.37 en el clúster no cuenta ninguna de las métricas nuevas. Los flujos que pasan por él cuentan dos veces en
  la estimación de tráfico saliente hasta que se actualizan todos los nodos.

### Estimaciones de coste para operadores {#cost-estimates-for-operators}

La página de uso del operador estima lo que te cuesta cada organización, como base para tus precios. Es una estimación
solo para los operadores de la plataforma: con ella no se factura nada, y las organizaciones nunca ven las tarifas ni
los costes.

```toml
[metering]
  enabled = true
  egress_cost_per_gib = 0.12              # USD por GiB que envían los servidores
  database_cost_per_gib_month = 0.17      # USD por GiB-mes en la base de datos: grabaciones de terminal
  # USD por GiB-mes fuera de la base de datos: grabaciones de escritorio, almacenamiento de Procy
  object_cost_per_gib_month = 0.02
  [metering.fixed_monthly_costs]          # USD al mes que ninguna organización causa por sí sola, mostrados aparte
    servers = 26.00
    database = 30.00
    load_balancer = 18.00
```

Las tarifas no tienen valores predeterminados: los precios varían según el proveedor y la región, y una tarifa inventada
mostraría un coste erróneo. Una parte sin tarifa no muestra ningún coste, y tampoco el total, hasta que defines una; en
la página también puedes probar otras tarifas. `egress_cost_per_gib` recurre a `[billing] egress_cost_per_gib` si no
está definido. Usa los precios de lista actuales de tu proveedor, en USD, entre 0 y 1000. Los nombres de los costes
fijos son letras minúsculas, dígitos, espacios, `.`, `_` o `-`; como máximo 20.

Qué cuenta cada parte:

* **El tráfico saliente** es todo lo que envían los servidores, una vez: bytes de túneles en ambos sentidos, subidas
  leídas por los dispositivos y bytes de la API (el sitio web, la API, `procy connect`), sin `stream_bytes_to_user`: los
  bytes de terminales, escritorios y unidades en el sitio web, `procy connect` y las herramientas HTTP de los agentes
  llegan desde el dispositivo, y el servidor los reenvía como bytes de la API, así que sumar ambos los contaría dos
  veces. No se tienen en cuenta el tráfico entre nodos ni los niveles gratuitos.
* **La base de datos** son las grabaciones de terminal guardadas, en GiB-mes.
* **El almacenamiento de objetos** son las grabaciones de escritorio y los archivos del almacenamiento de Procy
  guardados, en GiB-mes. Las descargas y solicitudes del almacenamiento de Procy se miden, pero aquí no tienen tarifa.

Los costes fijos se enumeran aparte y nunca se reparten entre organizaciones. La página exporta las cifras en CSV.

Volver a la 0.37 no requiere nada para la medición: las funciones de la base de datos responden como antes para todas
las métricas que conoce la 0.37, y la 0.37 ignora las métricas nuevas y los ajustes de costes.

## Planes y límites {#plans-and-limits}

```toml
[billing]
  enabled = true
  provider = "none"                      # planes, límites y periodos sin pagos
  plans_file = "/etc/rport/plans.toml"   # privado: nombres, precios, asignaciones, tarifas
  overage_review_above = 100.00          # retiene para un operador un mes cerrado con más excedente (USD)
  # implausible_growth_factor = 20       # no limita por una hora que supere tantas veces la hora media del mes
  # egress_cost_per_gib = 0.13           # alternativa a [metering] egress_cost_per_gib
```

Cuando se activa la facturación, cada organización sin registro de facturación recibe uno en el plan gratuito, pero sin
plan elegido: se mide y se muestra, sin límites de transferencia, y su límite de dispositivos no se toca. En cuanto un
operador establece su plan, se aplican los límites del plan y el límite de dispositivos sigue al plan. Un límite de
dispositivos fijado a mano después (`rportd org set-limit`) se conserva hasta que cambie el plan. Las organizaciones
nuevas que llegan por el registro empiezan con la prueba.

### El archivo de planes {#the-plans-file}

Los números son de ejemplo. Los tamaños son `B`, `KiB` … `TiB` (o `KB` … `TB`), las tarifas son bits por segundo
(`kbit`, `Mbit`, `Gbit`), los precios están en USD. Se rechazan las claves desconocidas.

```toml
free_plan = "free"            # las organizaciones sin registro están en él; sin precio, overage = "cap"

[trial]                       # la prueba de una organización nueva; limitada así hasta que haya un método de pago registrado
  plan = "team"
  days = 14
  max_clients = 25
  transfer = "25GiB"

[[plan]]
  id = "free"
  name = "Free"
  max_clients = 10            # el límite de dispositivos sigue al plan
  transfer_base = "10GiB"
  overage = "cap"             # el límite estricto se aplica al porcentaje hard_cap (100 de forma predeterminada)
  tunnel_rate_limit = "2Mbit" # cada conexión de túnel, en cada sentido
  throttle_rate = "256kbit"   # una vez superado el límite estricto

[[plan]]
  id = "team"
  name = "Team"
  base_price = 49.00          # al mes, incluye included_devices
  included_devices = 50
  price_per_device = 0.80     # cada dispositivo facturable por encima de ellos
  transfer_base = "250GiB"    # asignación = base + por dispositivo × dispositivos facturables
  transfer_per_device = "5GiB"
  overage = "bill"            # superada la asignación: overage_price_per_gib; sin límite estricto salvo un límite de gasto
  overage_price_per_gib = 0.20
  soft_cap = 80               # porcentaje: se avisa a los administradores
  provider_prices = { base = "price_…", devices = "price_…", overage = "price_…" }   # solo Stripe
```

El catálogo público de planes para una página de inicio es `GET /api/v1/plans` (sin ids del proveedor).

### Estado de facturación {#billing-status}

| Estado | Se cobra | Notas |
| --- | --- | --- |
| `paying` | sí | el valor predeterminado; en el plan gratuito eso es nada |
| `trial` | no, hasta `trial_ends_at` | después, de pago en el mismo plan con un método de pago; si no, el plan gratuito |
| `exempt` | nunca | requiere un motivo; `exempt_limits = "plan"` mantiene los límites del plan, `"none"` los quita |
| `comped` | no, hasta `comped_until` (el último día gratuito) | después, como una prueba que termina |

Los operadores establecen los planes y los estados en la consola o en la CLI; cada cambio se escribe en los registros de
auditoría de `_system` y de la organización:

```shell
rportd org set-plan acme team
rportd org set-billing acme trial --trial-ends 2026-12-08
rportd org set-billing partner exempt --reason "reseller partner" --exempt-limits none
rportd org set-billing acme comped --comped-until 2027-03-31 --reason "launch customer"
rportd org lift-cap acme --until 2026-12-01      # o --end, --extra-transfer 50GiB, --clear-fail-open
rportd org billing [acme]                        # todas las organizaciones, o una con sus periodos cerrados
rportd org approve-period acme 2026-11           # libera un periodo retenido
```

### Límites de transferencia {#transfer-limits}

Cada 5 minutos, un nodo compara la transferencia de este mes de cada organización (bytes de túneles en ambos sentidos más bytes de subidas) con su asignación:

| Estado | Cuándo | Efecto |
| --- | --- | --- |
| `normal` | por debajo del límite de aviso | ninguno |
| `soft` | al llegar al porcentaje `soft_cap` | se avisa a los administradores |
| `over` | por encima del 100 % en un plan que factura el excedente | se avisa; se acumula excedente |
| `capped` | al llegar al límite estricto | se avisa; los túneles bajan a `throttle_rate`; túneles y subidas nuevos reciben 403 `ERR_CODE_TRANSFER_LIMIT` |

El límite estricto es el porcentaje `hard_cap` en los planes `cap` (Free, y las pruebas sin método de pago), y el límite
de gasto de la organización en los planes que facturan el excedente. Los administradores establecen un límite de gasto
en la página **Facturación** (`PUT /api/v1/billing/spending-limit`).

Las sesiones de los dispositivos nunca se cierran y los túneles abiertos nunca se cortan: los comandos, scripts,
programaciones, la monitorización y las actualizaciones siguen funcionando. Cada conexión de túnel también se limita al
`tunnel_rate_limit` del plan, por sentido y por nodo. Los avisos se envían por correo una vez por tipo y mes; el final
de las pruebas y de los periodos bonificados sin método de pago se anuncia 14 y 3 días antes.

**Ante la duda, no limita.** El límite estricto no se aplica mientras la medición esté atascada (el uso más reciente de
una organización tiene más de 2 horas), ni cuando la última hora de una organización movió más de
`implausible_growth_factor` veces su hora media (al menos 10 GiB). El estado es entonces `over`, y `fail_open` indica el
motivo. Un mes que quedó sin limitar así sigue abierto hasta que un operador lo revisa y ejecuta
`rportd org lift-cap <id> --clear-fail-open`; los operadores reciben un correo una vez por organización y mes. Un
proceso que no puede leer los límites mantiene los últimos durante una hora y después solo aplica las tarifas por túnel.

### Periodos de facturación {#billing-periods}

Dos horas después de que termine un mes (UTC), se cierra para cada organización con cantidades congeladas: dispositivos
facturables (la media de los recuentos diarios de dispositivos, redondeada hacia arriba) y el día de pico, la
transferencia por tipo, la asignación y el excedente (en GiB enteros, redondeados hacia arriba), y los importes a los
precios del plan. El primer mes se prorratea desde el día en que empezó la facturación. El uso que llega después del
cierre se muestra, pero nunca se factura. Un mes se cierra con el estado y el plan vigentes a su final.

| Estado del periodo | Significado |
| --- | --- |
| `ready` | pendiente de cobro |
| `held` | excedente por encima de `overage_review_above`; espera la aprobación de un operador |
| `not_charged` | en prueba o bonificado todo el mes, o nada que cobrar |
| `never_charged` | exento |
| `reported` | enviado al proveedor de pagos |

Los administradores ven su plan, el uso frente a la asignación y los periodos cerrados en la página **Facturación**
(`GET /api/v1/billing`, `/billing/periods`). Los operadores ven los de todas las organizaciones en la consola
(`/api/v1/operator/billing…`). Los registros de facturación de una organización eliminada se conservan, desvinculados, a
efectos contables.

## Pagos con Stripe {#payments-with-stripe}

Con `provider = "stripe"`, las organizaciones con un plan de pago pagan a través de Stripe. El uso registrado por el
propio servidor sigue siendo la fuente de verdad: informa de cada mes cerrado a Stripe, y Stripe lo convierte en una
factura, cobra el dinero y calcula los impuestos sobre las ventas. Las organizaciones exentas nunca se envían a Stripe.

```toml
[billing]
  enabled = true
  provider = "stripe"
  plans_file = "/etc/rport/plans.toml"
  stripe_secret_key_file = "/run/secrets/stripe-key"          # clave secreta o restringida
  stripe_webhook_secret_file = "/run/secrets/stripe-webhook"   # el secreto de firma del endpoint, whsec_…
  return_url = "https://procy.example.com/billing"             # el pago y el portal vuelven aquí
  # stripe_automatic_tax = true                                # Stripe Tax en el pago (activado de forma predeterminada)
  # grace_days = 14                                            # servicio completo tras un pago fallido
  # read_only_days = 14                                        # después, solo lectura, y luego se propone la suspensión
```

Los secretos solo se leen de archivos, nunca del archivo de configuración, la base de datos ni la interfaz, y nunca se
registran. En un clúster, solo los procesos de la API necesitan los ajustes de Stripe; los procesos de dispositivos
mantienen `provider = "none"`.

### Configurar Stripe {#set-up-stripe}

El servidor crea clientes, sesiones de pago, sesiones del portal y eventos de medidor. Nunca crea productos, precios ni medidores; configúralos tú:

1. **Medidores**, uno por métrica, con agregación *sum* y las claves de carga útil predeterminadas
   (`stripe_customer_id`, `value`): dispositivos adicionales (dispositivos facturables por encima de los incluidos en el
   plan) y GiB de excedente. Todos los planes pueden compartirlos.
2. **Precios** por plan: un precio base mensual con licencia, y precios por uso para los dispositivos adicionales y el
   excedente, respaldados por los medidores. Pon sus ids en el `provider_prices` del plan.
3. **Un endpoint de webhook** en `https://<server>/api/v1/billing/webhook` con los eventos `checkout.session.completed`,
   `customer.subscription.created`, `customer.subscription.updated`, `customer.subscription.deleted`,
   `customer.subscription.trial_will_end`, `invoice.paid` e `invoice.payment_failed`. Fíjalo a una versión de la API de
   la línea de versiones del servidor (`2026-10-28.endive` o una versión `.endive` posterior): los eventos de otra línea
   se rechazan con 400 y Stripe los reintenta.
4. **Un periodo de gracia para la finalización de facturas** (Billing → Invoice settings) de **al menos 6 horas** (hasta
   72) para las facturas del ciclo de suscripción con precios por uso. El uso solo cuenta en una factura mensual si
   llega antes de que la factura se finalice, de forma predeterminada una hora después de que termine el mes; el
   servidor cierra el mes dos horas después de que termine e informa en los 15 minutos siguientes. Sin ese periodo, el
   uso queda registrado en Stripe pero no se factura.
5. **Registros de Stripe Tax** para los lugares donde recaudas impuestos, y el **portal de clientes** (métodos de pago,
   facturas, identificadores fiscales, cancelación). Los cambios de plan pasan por el servidor, para que los límites
   cambien con el precio.

### Cómo funciona {#how-it-works}

* **Pago.** El administrador de una organización elige un plan en la página **Facturación**. El servidor crea el cliente
  de Stripe y un pago de suscripción, con su ciclo de facturación anclado al día 1 del mes siguiente (UTC) y el primer
  mes parcial prorrateado, Stripe Tax activado, y la dirección de facturación y los identificadores fiscales recogidos.
  Con una suscripción activa, un plan nuevo reemplaza al instante los precios de la suscripción.
* **Uso a mes vencido.** Para cada periodo cerrado pendiente de cobro, un evento de medidor por organización y métrica
  (dispositivos adicionales, GiB de excedente) con el identificador `procy:<organization>:<metric>:<YYYY-MM-01>`. Las
  cantidades cero no se envían; los periodos retenidos esperan a un operador.
* **Conciliación.** Cada día, cada informe se compara con el resumen de eventos de medidor de Stripe: si coincide, queda
  `confirmed`; si no hay nada al cabo de 6 horas, se vuelve a enviar con el mismo identificador; cualquier otra cosa es
  un `mismatch` para los operadores, que nunca se corrige automáticamente.
* **Los webhooks** no llevan sesión: la cabecera `Stripe-Signature` se verifica (con 5 minutos de tolerancia) antes de
  analizar nada. El id de cada evento se registra en la misma transacción que lo aplica, así que una repetición no
  cambia nada y Stripe reintenta un fallo. Los eventos de suscripción desordenados se ignoran. Los cambios se auditan
  con el actor `billing:stripe` y el id del evento.
* **Gestión de impagos.** Un pago fallido inicia `grace_days` de servicio completo y envía un correo a los
  administradores de la organización. Después, la organización pasa a **solo lectura**: los usuarios inician sesión y lo
  ven todo, pero cualquier cambio se rechaza con 403 `ERR_CODE_BILLING_READ_ONLY` (sin trabajos, túneles, subidas ni
  cambios de configuración nuevos; las ejecuciones programadas se pausan). Los dispositivos siguen conectados, los
  túneles abiertos se mantienen y el portal de clientes sigue funcionando. Tras otros `read_only_days`, **se propone la
  suspensión** a los operadores, que la confirman. Un pago correcto lo restablece todo al instante. Una suscripción
  cancelada pasa la organización al plan gratuito, nunca a la suspensión.

### API {#api}

| Método | Ruta | Para |
| --- | --- | --- |
| `POST` | `/billing/webhook` | Stripe (con verificación de firma, sin sesión) |
| `GET` | `/billing/payment` | administradores: suscripción, método de pago, estado de impago |
| `GET` | `/billing/invoices?limit` | administradores: las últimas facturas, con enlaces a las páginas de Stripe |
| `POST` | `/billing/portal` | administradores: un enlace al portal de clientes de Stripe |
| `POST` | `/billing/checkout` `{"plan": "team"}` | administradores: un enlace de pago, o el plan cambiado sin más |
| `GET` | `/operator/billing/provider/accounts` | operadores: el cliente, la suscripción y el estado de impago de cada organización |
| `GET` | `/operator/billing/provider/reports?period=YYYY-MM` | operadores: el uso informado y su conciliación |
| `GET` | `/operator/billing/provider/stats` | operadores: los contadores de webhooks e informes de este nodo |
| `POST` | `/operator/billing/provider/accounts/{id}/restore` | operadores: sacar de solo lectura sin un pago |
| `POST` | `/operator/billing/provider/accounts/{id}/confirm-suspension` | operadores: suspender una organización cuya suspensión se ha propuesto |
