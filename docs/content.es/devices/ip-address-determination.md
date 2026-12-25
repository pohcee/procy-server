---
title: "Dirección IP externa de los dispositivos"
weight: 80
slug: "ip-address-determination"
source_hash: 5257d5068a329c2a481f3315eb535cdfba2bc6f726e30d0179717e3c77c7b19f
---
{{< toc >}}

Procy puede mostrar las direcciones IPv4 e IPv6 públicas que usa cada dispositivo en internet. El cliente las averigua
consultando un servicio externo del tipo «cuál es mi IP». Esto funciona incluso cuando el servidor está detrás de un balanceador de carga o de un proxy
inverso, como en Procy alojado, y solo ve la dirección del proxy. Se aplica a Procy alojado y a los servidores autoalojados.

La función está desactivada de forma predeterminada, por privacidad:

- genera algo de tráfico adicional;
- el servicio al que preguntas puede registrar las peticiones y saber así dónde están tus dispositivos. El cliente no envía ningún user agent, así que las
  peticiones no identifican a Procy a primera vista.

## Activarla {#turn-it-on}

Define `ip_api_url` en la sección `[client]` de `rport.conf` y reinicia el cliente:

```toml
[client]
  ip_api_url = "https://api.seeip.org/jsonip"
  ## Cada cuánto comprobarlo, en minutos. Por defecto, 30.
  #ip_refresh_min = 30
```

Las direcciones aparecen como `ext_ip_addresses` en los datos del dispositivo en la API. La interfaz web aún no las muestra.

## Qué servicios funcionan {#which-services-work}

Funciona cualquier servicio que responda a las peticiones IPv4 e IPv6 con un JSON como este:

```json
{"ip": "<IP ADDRESS>"}
```

Los demás campos de la respuesta se ignoran. Se sabe que estos funcionan:

- `https://api.seeip.org/jsonip`
- `https://api64.ipify.org?format=json`

{{< hint type=note title="IPv4 e IPv6" >}}
Comprueba que un servicio responde por ambos antes de usarlo: `curl -4 <URL>` y `curl -6 <URL>`.
{{< /hint >}}

## Tener tu propio servicio {#run-your-own-service}

Los servicios públicos pueden desaparecer o bloquearte tras demasiadas peticiones. Para evitar ambas cosas, ten tu propio servicio en cualquier servidor web.
Basta con este script PHP:

```php
<?php
header('Content-Type: application/json; charset=utf-8');
echo json_encode(['ip' => $_SERVER['REMOTE_ADDR']]);
```

Para protegerlo con autenticación HTTP básica, pon el usuario y la contraseña en la URL:
`ip_api_url = "https://user:password@ip.example.com"`.
