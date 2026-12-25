---
title: "Túneis RDP no navegador"
weight: 30
slug: rdp-proxy
source_hash: 598a7d12fad82e32bdd12b6815da679826d69bb3c426b8cea215a652afc6290a
---
{{< toc >}}

**Somente auto-hospedado.** Um servidor Procy auto-hospedado pode mostrar uma área de trabalho remota do Windows no seu navegador, então você não precisa de um cliente RDP. No Procy hospedado, e em servidores sem essa configuração, abra um túnel RDP e conecte-se com qualquer cliente RDP (veja [gerenciar túneis](/docs/remote-access/managing-tunnels/#connect)).

{{< hint type=tip >}}
A [área de trabalho remota no navegador](/docs/remote-access/remote-desktop/), mais recente, não precisa de túnel nem de página de login, entra com credenciais salvas e verifica o certificado da máquina. Use-a, a menos que você precise do túnel. As duas podem ser configuradas no mesmo servidor.
{{< /hint >}}

{{< hint type=note >}}
Isso abre uma porta no servidor, então segue a configuração de [portas públicas](/docs/hosted/organizations/#public-ports) da sua organização: com as portas públicas desativadas, o recurso não fica disponível. A [área de trabalho remota no navegador](/docs/remote-access/remote-desktop/) funciona de qualquer forma.
{{< /hint >}}

## Como funciona {#how-it-works}

O servidor abre um túnel RDP até o dispositivo e coloca seu proxy HTTPS na frente dele. Quando você abre o endereço do proxy, o servidor mostra uma pequena página de login (nome de usuário, senha, domínio, segurança e teclado). Depois que você entra, o navegador conversa com o servidor por um WebSocket, e o servidor se conecta à porta RDP por meio do daemon de proxy do Apache Guacamole, o `guacd`.

{{< mermaid class="text-center">}}
flowchart LR
  0[Seu navegador] -->|HTTPS, WebSocket| 1[Servidor Procy] --> 2[guacd] --> 3[Túnel RDP] --> 4[Cliente Procy] --> 5[RDP do Windows]
{{< /mermaid >}}

## Pré-requisitos {#prerequisites}

* O [proxy HTTPS de túneis](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages): `tunnel_proxy_cert_file` e `tunnel_proxy_key_file` em `[server]`.
* O `guacd` (1.4.x), em execução em um local que o `rportd` consiga alcançar. Você não precisa de uma instalação completa do Guacamole, apenas do daemon, que não precisa de configuração.

## Instalar o guacd {#install-guacd}

Escolha uma opção:

* Instale o pacote `guacd` da sua distribuição, se ela tiver um.
* Compile o servidor Guacamole a partir do código-fonte, como descrito no [guia de instalação do Guacamole](https://guacamole.apache.org/doc/gug/installing-guacamole.html).
* Execute-o no Docker, na rede do host, para que ele alcance os túneis que o `rportd` abre em `127.0.0.1`:

  ```shell
  docker run -d --name=guacd --net=host --restart unless-stopped lscr.io/linuxserver/guacd
  ```

## Configurar o servidor {#configure-the-server}

Aponte o `rportd` para o `guacd` na seção `[server]` do `rportd.conf` e reinicie o `rportd`:

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
  guacd_address = "127.0.0.1:4822"
```

A partir daí, `GET /api/v1/status` informa `"browser_rdp": true` em `capabilities`.

## Abrir uma área de trabalho {#open-a-desktop}

Crie o túnel com o esquema `rdp` e o proxy ativado:

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=3389 \
  -d scheme=rdp \
  -d http_proxy=1 \
  -d acl=203.0.113.7 | jq
```

Abra `https://procy.example.com:<lport>/` (ou o `tunnel_url` da resposta, com [subdomínios](/docs/remote-access/tunnels-on-subdomains/)) e entre com uma conta do Windows.

A página de login pode ser preenchida com parâmetros de consulta, por exemplo `/?username=Administrator&width=1280&height=800&security=nla&keyboard=en-us-qwerty`. A senha não pode ser passada dessa forma.

`username`
: A conta com a qual entrar.

`width`, `height`
: O tamanho da tela em pixels. Padrão 1024 × 768.

`security`
: `any`, `nla`, `nla-ext`, `tls`, `vmconnect` ou `rdp`. O Windows normalmente usa `nla`. Veja a [documentação do Guacamole](https://guacamole.apache.org/doc/gug/configuring-guacamole.html#authentication-and-security).

`keyboard`
: O layout do *seu* teclado: `en-us-qwerty`, `en-gb-qwerty`, `de-de-qwertz`, `de-ch-qwertz`, `fr-fr-azerty`, `fr-be-azerty`, `fr-ch-qwertz`, `it-it-qwerty`, `es-es-qwerty`, `es-latam-qwerty`, `pt-br-qwerty`, `hu-hu-qwertz`, `ja-jp-qwerty`, `no-no-qwerty`, `sv-se-qwerty` ou `tr-tr-qwerty`.
