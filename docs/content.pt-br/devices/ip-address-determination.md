---
title: "Endereço IP externo (público) dos dispositivos"
weight: 80
slug: "ip-address-determination"
source_hash: 5257d5068a329c2a481f3315eb535cdfba2bc6f726e30d0179717e3c77c7b19f
---
{{< toc >}}

O Procy pode mostrar os endereços IPv4 e IPv6 públicos que cada dispositivo usa na internet. O cliente os descobre
consultando um serviço externo do tipo "qual é o meu IP". Isso funciona mesmo quando o servidor fica atrás de um balanceador de carga ou de um proxy
reverso, como no Procy hospedado, e só vê o endereço do proxy. Vale para o Procy hospedado e para servidores auto-hospedados.

O recurso vem desativado por padrão, por privacidade:

- ele gera um pouco de tráfego extra;
- o serviço consultado pode registrar as requisições e assim descobrir onde estão os seus dispositivos. O cliente não envia user agent, então as
  requisições não identificam o Procy à primeira vista.

## Ativar {#turn-it-on}

Defina `ip_api_url` na seção `[client]` do `rport.conf` e reinicie o cliente:

```toml
[client]
  ip_api_url = "https://api.seeip.org/jsonip"
  ## Com que frequência verificar, em minutos. Padrão: 30.
  #ip_refresh_min = 30
```

Os endereços aparecem como `ext_ip_addresses` nos dados do dispositivo na API. A interface web ainda não os mostra.

## Quais serviços funcionam {#which-services-work}

Qualquer serviço que responda a requisições IPv4 e IPv6 com um JSON como este funciona:

```json
{"ip": "<IP ADDRESS>"}
```

Os outros campos da resposta são ignorados. Estes sabidamente funcionam:

- `https://api.seeip.org/jsonip`
- `https://api64.ipify.org?format=json`

{{< hint type=note title="IPv4 e IPv6" >}}
Verifique se um serviço responde pelos dois antes de usá-lo: `curl -4 <URL>` e `curl -6 <URL>`.
{{< /hint >}}

## Ter o seu próprio serviço {#run-your-own-service}

Serviços públicos podem desaparecer ou bloquear você depois de requisições demais. Para evitar as duas coisas, rode o seu próprio em qualquer servidor web.
Este script PHP é tudo o que precisa:

```php
<?php
header('Content-Type: application/json; charset=utf-8');
echo json_encode(['ip' => $_SERVER['REMOTE_ADDR']]);
```

Para protegê-lo com autenticação HTTP básica, coloque o usuário e a senha na URL:
`ip_api_url = "https://user:password@ip.example.com"`.
