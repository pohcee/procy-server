---
title: "Referencia de la API REST"
weight: 30
slug: api-reference
source_hash: fb07f91e4f08aaca48907d9d4b36ea4b127db108f9731ab6e0870ef61738603e
---

Todo lo que hace la interfaz web pasa por la API REST de Procy, así que también puedes automatizarlo. La referencia completa de
endpoints, parámetros y respuestas se genera a partir de la descripción OpenAPI:

{{< button href="/docs/api/" >}}Abrir la referencia de la API{{< /button >}}

## Conceptos básicos {#basics}

**URL base**
: `https://procy.sh/api/v1` en Procy alojado. En un servidor autoalojado, `https://<your server>/api/v1`.

**Autenticación**
: Autenticación HTTP básica con tu nombre de usuario y un [token de API](/docs/api-and-cli/api-authentication/). En Procy
  alojado, el nombre de usuario es la dirección de correo con la que inicias sesión. Un token actúa en la organización en la que se creó.

**Formato**
: Las peticiones y respuestas son JSON, excepto las subidas de archivos (formulario multipart). Los resultados están en `data`, y las listas también incluyen
  `meta.count`; los errores son una lista en `errors`, cada uno con `code`, `title` y `detail`.

**Listas**
: La mayoría de los endpoints de listas aceptan `sort=<field>` (`-<field>` para orden descendente), `filter[<field>]=<value>` (separa
  los valores con comas para que coincida cualquiera de ellos) y `page[limit]` / `page[offset]`. Con curl, pasa `-g` para que los corchetes se envíen
  tal cual.

**Salida en directo**
: Los comandos, los scripts, los elementos de la biblioteca y las subidas también tienen endpoints WebSocket en `/api/v1/ws/` que transmiten
  los resultados a medida que los dispositivos los informan.

**Límites**
: Los cuerpos de las peticiones están limitados a 10 KB (las subidas de archivos, a 10 MB) de forma predeterminada. Tras
varios inicios de sesión fallidos, el servidor
  responde `429` durante un tiempo.

```shell
curl -s -u 'you@example.com:<api-token>' https://procy.sh/api/v1/clients | jq '.data[].name'
```

## Por dónde empezar {#where-to-start}

| Tarea | Guía |
| --- | --- |
| Abrir, enumerar y cerrar túneles | [Gestionar túneles](/docs/remote-access/managing-tunnels/#manage-tunnels-through-the-api) |
| Ejecutar comandos en dispositivos | [Ejecutar comandos](/docs/automation/command-execution/#run-through-the-api) |
| Elementos de la biblioteca y scripts | [Scripts y la biblioteca](/docs/automation/scripts/#library-entries-through-the-api) |
| Programaciones | [Programaciones](/docs/automation/schedules/#schedules-through-the-api) |
| Enviar archivos | [Enviar archivos](/docs/automation/file-reception/#send-a-file-through-the-api) |
| Entradas del almacén seguro | [Almacén seguro](/docs/automation/vault/#use-the-vault-through-the-api) |
| Copias al almacenamiento en la nube y unidades en la nube | [Almacenamiento en la nube](/docs/remote-access/cloud-storage/#through-the-api) |
| Copias de seguridad de dispositivos | [Copias de seguridad](/docs/devices/backups/#through-the-api) |
| Almacenamiento compartido y solicitudes de funciones que activan los operadores | [Almacenamiento compartido](/docs/remote-access/shared-storage/#through-the-api) |
| Desde el shell | [procy-cli](/docs/api-and-cli/cli/) |
