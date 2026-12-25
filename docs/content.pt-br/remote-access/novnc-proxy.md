---
title: "VNC no navegador"
weight: 40
slug: novnc-proxy
source_hash: 77cbd222d0900703ae9997527c7fa1533ebeb43ad1e0392960505dba391b3eb5
---
{{< toc >}}

**Somente auto-hospedado.** Um servidor Procy auto-hospedado pode mostrar uma área de trabalho VNC no seu navegador com o [noVNC](https://novnc.com/), então você não precisa de um visualizador VNC, e a sessão trafega por HTTPS em vez do protocolo VNC sem criptografia. No Procy hospedado, e em servidores sem essa configuração, abra um túnel VNC e use um visualizador VNC (veja [gerenciar túneis](/docs/remote-access/managing-tunnels/#connect)).

{{< hint type=note >}}
Isso abre uma porta no servidor, então segue a configuração de [portas públicas](/docs/hosted/organizations/#public-ports) da sua organização: com as portas públicas desativadas, o recurso não fica disponível. Nesse caso, use a [área de trabalho remota no navegador](/docs/remote-access/remote-desktop/) ou um visualizador VNC com `procy forward`.
{{< /hint >}}

## Como funciona {#how-it-works}

O servidor abre um túnel até a porta VNC do dispositivo e o disponibiliza somente em localhost. Na frente dele, o proxy HTTPS do servidor serve o aplicativo noVNC na porta do túnel no servidor e repassa o tráfego VNC por um WebSocket. Abrir esse endereço em um navegador inicia a sessão.

## Pré-requisitos {#prerequisites}

* O [proxy HTTPS de túneis](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages): `tunnel_proxy_cert_file` e `tunnel_proxy_key_file` em `[server]`.
* O aplicativo noVNC no sistema de arquivos do servidor. O Procy é testado com o noVNC 1.3.0.

## Instalar o noVNC {#install-novnc}

Baixe o noVNC e descompacte-o em um local que o `rportd` consiga ler, por exemplo:

```shell
cd /tmp
curl -LO https://github.com/novnc/noVNC/archive/refs/tags/v1.3.0.zip
sudo unzip -d /var/lib/rport v1.3.0.zip
rm -f v1.3.0.zip
```

Isso deixa o aplicativo em `/var/lib/rport/noVNC-1.3.0`.

## Configurar o servidor {#configure-the-server}

Defina `novnc_root` na seção `[server]` do `rportd.conf` com esse diretório e reinicie o `rportd`:

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
  novnc_root = "/var/lib/rport/noVNC-1.3.0"
```

A partir daí, `GET /api/v1/status` informa `"browser_vnc": true` em `capabilities`.

## Abrir uma área de trabalho {#open-a-desktop}

Crie o túnel com o esquema `vnc` e o proxy ativado:

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=5900 \
  -d scheme=vnc \
  -d http_proxy=1 \
  -d acl=203.0.113.7 | jq
```

Abra `https://procy.example.com:<lport>/` (ou o `tunnel_url` da resposta, com [subdomínios](/docs/remote-access/tunnels-on-subdomains/)) e digite a senha VNC do dispositivo.
