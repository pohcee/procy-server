---
title: "Facturación y uso"
weight: 50
slug: billing-and-usage
source_hash: d58ff828478d1c59e258f7844155590b10a4e3f45f07a58845d7573996553097
---
{{< toc >}}

Esta página explica los planes de Procy alojado, la prueba gratuita, cómo se paga y qué muestra la página Uso. Está pensada para
los administradores de organizaciones en procy.sh. Solo los miembros de **Administradores** ven las páginas **Facturación** y **Uso**.
Los servidores autoalojados no tienen facturación salvo que su operador la configure; consulta
[Pagos con Stripe](/docs/self-hosting/payment-provider/).

{{< hint type=note title="Versión preliminar" >}}
Procy alojado está en versión preliminar. Los planes y los precios pueden cambiar.
{{< /hint >}}

## Planes {#plans}

Los planes y precios actuales están en la página de inicio de [procy.sh](https://procy.sh). Un plan define:

- un **precio mensual**, que incluye cierto número de dispositivos, más un precio por cada dispositivo adicional;
- el número máximo de dispositivos que puedes registrar;
- una **transferencia incluida**: cuántos datos pueden mover cada mes los túneles y las subidas de archivos;
- qué ocurre al superar lo incluido: en algunos planes pagas la transferencia adicional (**excedente**); en otros, la transferencia
  está limitada.

La prueba incluye todas las funciones: dispositivos, comandos, scripts, túneles, programaciones, el almacén seguro y los miembros del equipo.

### Qué cuenta como dispositivo {#what-counts-as-a-device}

Un dispositivo cuenta para un día (UTC) si estuvo conectado en algún momento de ese día. Los dispositivos registrados que nunca
se conectan no cuentan. Tus **dispositivos facturables** del mes son la media de los recuentos diarios, redondeada hacia arriba, de modo que un
dispositivo que solo está encendido parte del mes cuesta solo esa parte del mes.

### Qué cuenta como transferencia {#what-counts-as-transfer}

La transferencia es lo que transportan tus túneles en ambos sentidos, más los archivos que subes a los dispositivos. Los comandos, los scripts,
las programaciones, la monitorización y la propia interfaz web no cuentan.

El [almacenamiento en la nube](/docs/remote-access/cloud-storage/) tampoco cuenta, y no cuesta nada en Procy: sus archivos van
directamente entre tus dispositivos y tu propio bucket de Google Cloud Storage, nunca a través de Procy. Google te factura el
bucket, sus peticiones y su tráfico saliente.

### Almacenamiento de Procy {#procy-storage}

El [almacenamiento compartido](/docs/remote-access/shared-storage/) en el **almacenamiento de Procy** se guarda en un
bucket que gestiona Procy, así que se mide por organización: el máximo guardado cada día, los bytes descargados de él y
las solicitudes a él. Estas cifras se facturarán; aún no se ha decidido cómo ni a qué precio, y ahora no se cobra nada
por ellas. El almacenamiento compartido en tu propio bucket no se mide: Google te lo factura. Ninguno de los dos cuenta
como transferencia.

## La prueba gratuita {#the-free-trial}

Cada organización nueva empieza con una prueba gratuita. No necesitas método de pago para empezar. La página de facturación muestra cuántos
días quedan, y un aviso se lo recuerda a los administradores 14 días y 3 días antes de que termine.

Cuando termina la prueba:

- si hay un método de pago registrado, la organización continúa con su plan y se factura mensualmente;
- si no lo hay, pasa al plan gratuito, con sus límites más bajos. No se elimina nada. Los dispositivos que superen el límite del plan
  gratuito no pueden conectarse hasta que elijas un plan.

## Pagar Procy {#pay-for-procy}

Los pagos se gestionan a través de [Stripe](https://stripe.com). Procy nunca ve los datos de tu tarjeta.

Abre **Uso y facturación → Facturación** en la navegación. Desde ahí puedes:

- **Añadir método de pago**: abre el pago de Stripe. Cuando se completa, empieza tu suscripción.
- **Cambiar de plan**: escribe el ID del plan que aparece en la lista de precios, por ejemplo `team`. El plan y sus límites cambian
  al instante.
- **Gestionar pago**: abre el portal de cliente de Stripe. Actualiza tu tarjeta, consulta y descarga facturas, o cancela.

Se factura mensualmente. El precio base se cobra por adelantado. Los dispositivos adicionales y el excedente de un mes se facturan a
principios del mes siguiente. Cada mes se cierra dos horas después de terminar, y sus cantidades quedan fijadas: el uso que
llega más tarde aparece en la página Uso, pero nunca se factura.

Si cancelas, la organización pasa al plan gratuito al final del período de facturación. No se elimina nada.

### Límite de gasto {#spending-limit}

En un plan que factura excedente, puedes fijar un **Límite de gasto** en la página Facturación: el excedente máximo que quieres pagar
en un mes. Alcanzarlo funciona como un tope de transferencia (ver más abajo). Déjalo vacío para no tener límite.

## Cuando alcanzas la transferencia incluida {#when-you-reach-the-transfer-allowance}

| Dónde estás | Qué ocurre |
| --- | --- |
| 80 % de lo incluido | Los administradores ven un aviso. No se limita nada. |
| 100 %, en un plan con excedente | Los administradores ven un aviso. Empieza a contar el excedente. No se limita nada. |
| El tope (plan limitado o límite de gasto alcanzado) | No hay túneles ni subidas nuevos hasta el mes siguiente. Los túneles abiertos siguen, más lentos. |

Pase lo que pase, **los dispositivos siguen conectados**. Los comandos, scripts, programaciones y la monitorización siguen funcionando, y los
túneles abiertos nunca se cortan. Los límites se restablecen al principio de cada mes (UTC). Para seguir de inmediato, sube tu límite
de gasto o cambia a un plan mayor.

## Si falla un pago {#if-a-payment-fails}

Stripe vuelve a intentar el pago. Procy avisa por correo a los administradores y les muestra un aviso.

1. **Los primeros 14 días:** todo sigue funcionando. Usa **Gestionar pago** para pagar.
2. **Los 14 días siguientes:** la organización queda en **solo lectura**. Puedes iniciar sesión y verlo todo, pero se rechazan los cambios, los
   trabajos nuevos, los túneles y las subidas, y las programaciones se pausan. Los dispositivos siguen conectados y los túneles abiertos siguen activos.
3. **Después:** la organización puede quedar suspendida. Nadie puede iniciar sesión y los dispositivos no pueden conectarse.

Pagar la factura vencida lo restablece todo al instante.

## La página Uso {#the-usage-page}

**Uso y facturación → Uso**, en la navegación, muestra lo que tu organización consumió en un mes. Elige el mes en la parte superior. Se actualiza
cada pocos minutos.

- **Transferencia**: transferencia de túneles y subidas, frente a lo incluido en tu plan.
- **Dispositivos facturables**: el recuento facturable hasta ahora, con el día de máximo y el mayor número de dispositivos conectados a la vez.
- **Trabajos ejecutados** y **Subidas a dispositivos**.
- **Transferencia diaria**: transferencia por día UTC, dividida en datos hacia ti, datos hacia los dispositivos y subidas.
- **Dispositivos con más transferencia**: los dispositivos que más datos movieron este mes. Úsalo para averiguar qué agotó lo
  incluido.
- **También medido**: días-dispositivo, horas de dispositivo conectado y mediciones de monitorización. Esto no se factura.
- **Almacenamiento de Procy**, si tu organización lo usa: **Almacenamiento de Procy, máximo guardado**, **Almacenamiento de Procy, descargado** y
  **Almacenamiento de Procy, solicitudes**. Tus propios buckets no se cuentan aquí.

La transferencia se cuenta en bytes de carga útil. La sobrecarga del cifrado y los protocolos no se cuenta.
