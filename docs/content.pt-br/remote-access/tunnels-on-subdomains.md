---
title: "Túneis em subdomínios"
weight: 50
slug: tunnels-on-subdomains
source_hash: 6c0d47bbc17e80110604e09c075ae2f66254f7484694bd9e54c94d067e0bba73
---
{{< toc >}}

**Somente auto-hospedado.** Um servidor auto-hospedado pode publicar túneis para o navegador em um subdomínio aleatório na porta 443, como `https://pio0toazivaeGheif2.tunnels.example.com`, em vez de uma porta aleatória como `https://procy.example.com:34567`. Use isso onde os firewalls bloqueiam conexões de saída para portas incomuns.

Os subdomínios são feitos para túneis que passam pelo proxy HTTPS do servidor: páginas web com o [proxy reverso](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages), [VNC no navegador](/docs/remote-access/novnc-proxy/) e [RDP no navegador](/docs/remote-access/rdp-proxy/). Túneis de porta simples (como SSH) continuam com a sua porta.

Um túnel em um subdomínio continua sendo uma porta pública, acessível por qualquer pessoa que descubra o nome dele. Ele segue a configuração de [portas públicas](/docs/remote-access/managing-tunnels/#public-ports-in-your-organization) da organização como qualquer outro túnel: com as portas desativadas, nenhum é aberto, e quando uma lista de IPs é obrigatória o proxy precisa de uma lista, sem nenhuma entrada maior que /8 para IPv4 ou /32 para IPv6. Alterar a lista encerra as páginas e websockets abertos a partir de endereços que ela não permite mais.

O `rportd` roteia os subdomínios com o [Caddy](https://caddyserver.com/). Ele mesmo inicia, configura e encerra o Caddy; você não escreve nenhuma configuração do Caddy.

## Pré-requisitos {#prerequisites}

* O [proxy HTTPS de túneis](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages) está ativado.
* O Caddy está instalado no mesmo host que o `rportd` (não em um contêiner separado; o `rportd` se comunica com ele por um socket Unix).
* Um registro DNS curinga e um certificado curinga para os subdomínios.

### Instalar o Caddy {#install-caddy}

Instale o Caddy [com o seu gerenciador de pacotes](https://caddyserver.com/docs/install#debian-ubuntu-raspbian), para que ele seja atualizado junto com o sistema operacional, ou baixe o binário:

```bash
sudo curl -L "https://caddyserver.com/api/download?os=linux&arch=amd64" -o /usr/local/bin/caddy
sudo chmod +x /usr/local/bin/caddy
```

Depois:

* **Permita que ele use a porta 443.** Nem o `rportd` nem o Caddy são executados como root, então dê ao Caddy essa capacidade: `sudo setcap 'cap_net_bind_service=+ep' $(which caddy)`. Se o `setcap` não existir, instale o `libcap2-bin`.
* **Desative o serviço próprio do Caddy**, se o pacote tiver instalado um, para que ele não concorra com o Caddy que o `rportd` inicia: `sudo systemctl disable --now caddy`.

### Registro DNS curinga {#wildcard-dns-record}

Crie um registro curinga para os subdomínios, por exemplo `*.tunnels.example.com` apontando para o servidor. A API e a interface web podem estar dentro do mesmo curinga (por exemplo `*.example.com` para os túneis e `procy.example.com` para a API); nesse caso, você não precisa de um segundo registro.

### Certificado curinga {#wildcard-certificate}

Você precisa de um certificado para `*.tunnels.example.com`. Com o Let's Encrypt, um curinga exige o desafio DNS:

```bash
sudo certbot certonly --manual --preferred-challenges dns -d '*.tunnels.example.com'
```

O certbot mostra um registro TXT a ser criado e então aguarda. Verifique se o registro está visível antes de continuar:

```shell
dig -t txt _acme-challenge.tunnels.example.com
```

Verifique se o resultado é um certificado curinga:

```bash
openssl x509 -noout -subject -in /etc/letsencrypt/live/tunnels.example.com/fullchain.pem
```

O usuário com o qual o `rportd` é executado (normalmente `rport`) precisa conseguir ler o certificado e a chave. O Let's Encrypt os deixa legíveis somente para o root; dê ao usuário `rport` acesso de leitura, por exemplo por meio de um grupo.

## Configurar o servidor {#configure-the-server}

Há duas disposições possíveis:

1. **Portas separadas:** os subdomínios escutam na 443, e a API e a interface web em outra porta (como 8443), com o seu próprio servidor web integrado.
2. **Porta compartilhada:** os subdomínios, a API e a interface web usam todos a 443. O Caddy roteia tudo, e a API roda atrás dele sem TLS.

### Portas separadas {#split-ports}

Adicione uma seção `[caddy-integration]` ao `rportd.conf`:

```toml
[caddy-integration]
  ## Caminho para o binário do caddy.
  caddy = "/usr/bin/caddy"
  ## Onde o caddy escuta os túneis em subdomínios.
  address = "0.0.0.0:443"
  ## O domínio sob o qual os subdomínios aleatórios são criados, sem o "*.".
  subdomain_prefix = "tunnels.example.com"
  ## O certificado curinga desse domínio.
  cert_file = "/etc/letsencrypt/live/tunnels.example.com/fullchain.pem"
  key_file = "/etc/letsencrypt/live/tunnels.example.com/privkey.pem"
```

A porta em `address` precisa ser diferente da porta em `[api] address`. Reinicie o `rportd`.

### Porta compartilhada {#shared-port}

Adicione o nome de host e o certificado da API à mesma seção:

```toml
  ## O nome de host da API e da interface web.
  api_hostname = "procy.example.com"
  ## O certificado dele, mesmo que o certificado curinga o cubra.
  api_cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  api_key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
  ## A porta de [api] address. A API precisa rodar sem TLS.
  api_port = "3000"
```

e execute a API nessa porta sem TLS (comente `cert_file` e `key_file` em `[api]`):

```toml
[api]
  address = "127.0.0.1:3000"
  #cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  #key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
```

Reinicie o `rportd`.

## Usar {#use-it}

Crie um túnel com o proxy para o navegador (`http_proxy=1` pela API, ou **Abrir no navegador pelo proxy HTTP integrado** no formulário do túnel). A resposta contém um `tunnel_url` com o subdomínio, e a interface web abre essa URL em vez da porta. `GET /api/v1/status` informa `"subdomain_tunnels": true` em `capabilities`.

## Solução de problemas {#troubleshooting}

1. Se o `rportd` não iniciar, leia o motivo com `journalctl -u rportd.service --no-pager -e` e consulte `/var/log/rport/rportd.log`.
2. Defina `log_level = "debug"` no `rportd.conf` para obter mais detalhes.
3. Liste as rotas atuais do Caddy e os subdomínios ativos (o socket fica no `data_dir` do servidor):

    ```bash
    curl -s http://localhost/config/apps/http/servers/srv0/routes \
      --unix-socket /var/lib/rport/caddy-admin.sock -H "host:unix" | jq
    ```
