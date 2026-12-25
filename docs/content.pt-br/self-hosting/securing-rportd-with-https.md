---
title: "HTTPS para a API e a interface web"
weight: 30
slug: securing-rportd-with-https
source_hash: 0cb09d5b448e9ceb70f5c037d282d5ea261937de5f2575fbce37cba9c2433740
---
{{< toc >}}

Sirva a API e a interface web de um servidor auto-hospedado por HTTPS. O próprio `rportd` faz isso, sem proxy reverso: com certificados do Let's Encrypt obtidos pelo seu cliente ACME integrado, ou com arquivos de certificado que você gerencia. No [procy.sh](https://procy.sh), isso já está feito para você.

{{< hint type=caution title="Use sempre criptografia" >}}
Mesmo na sua intranet. HTTP simples é trivial de interceptar, e as suas senhas e tokens trafegam em cada requisição.
{{< /hint >}}

## Usar o ACME integrado {#use-the-built-in-acme}

O cliente ACME integrado obtém e renova certificados do Let's Encrypt enquanto o servidor roda, sem reinícios. Você precisa de um nome de host com um registro DNS público apontando para o servidor. No `rportd.conf`:

```text
[api]
  address = "0.0.0.0:443"
  ## O nome de host precisa ter um registro DNS público antes de você iniciar o servidor.
  base_url = "https://procy.example.com"
  enable_acme = true
```

O Let's Encrypt valida a solicitação pela porta 443 ou pela porta 80; nenhuma outra porta funciona. Se a API não escutar na 443, responda à validação na porta 80, na seção `[server]`:

```text
[server]
  acme_http_port = 80
```

`acme_http_port` pode ser outra porta local, mas nesse caso o firewall ou um proxy precisa mapear a porta pública 80 para ela. Se você não puder expor a porta 80 ou 443 à internet, nem o ACME integrado nem o `certbot` funcionarão: use certificados de outra origem (abaixo).

Para o **proxy de túneis** do [noVNC](/docs/remote-access/novnc-proxy/), do [RDP](/docs/remote-access/rdp-proxy/) e de outros túneis HTTP, defina `tunnel_enable_acme = true` e um `tunnel_host` com um registro DNS público em `[server]`. O certificado é solicitado para o `tunnel_host`.

Os certificados ficam em `<data_dir>/acme`, normalmente `/var/lib/rport/acme`. Se algo der errado, execute o servidor com `log_level = "debug"` em `[logging]` para obter detalhes.

## Usar os seus próprios arquivos de certificado {#use-your-own-certificate-files}

Aponte o `rportd` para um certificado (ou uma cadeia) e a chave dele. A chave não pode ser protegida por senha. Quando os dois estão definidos, a API passa de HTTP para HTTPS:

```text
[api]
  address = "0.0.0.0:3000"
  ## Inclua os certificados intermediários no cert_file.
  cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
```

Reinicie o `rportd` depois de alterar os arquivos na configuração e verifique a instalação:

```shell
curl -Iv -u admin:$PASSWORD https://procy.example.com:3000/api/v1/status
```

### Obter certificados com o certbot {#get-certificates-with-certbot}

A porta 80 precisa estar livre e acessível pela internet enquanto o certbot roda. Se o `rportd` usar a porta 80, pare-o antes.

```shell
DOMAIN=procy.example.com
sudo apt install certbot
sudo certbot certonly -d $DOMAIN -n --agree-tos --standalone -m <YOUR_EMAIL>
# os arquivos do certbot só podem ser lidos pelo root: deixe o grupo rport lê-los
sudo chgrp -R rport /etc/letsencrypt/live/ /etc/letsencrypt/archive/
sudo chmod -R g+rX /etc/letsencrypt/live/ /etc/letsencrypt/archive/
```

A chave, os certificados e as cadeias ficam agora em `/etc/letsencrypt/live/$DOMAIN/`.

### Renovar {#renew-them}

No Ubuntu e no Debian, o pacote do certbot instala um timer do systemd que renova os certificados (veja `systemctl list-timers certbot*`). Em outros sistemas, execute `certbot -q renew` pelo cron duas vezes por dia.

{{< hint type=important title="Adicione um deploy hook" >}}
Sem ele, o `rportd` continua servindo o certificado antigo, e os novos arquivos podem não ser legíveis por ele. Adicione um script em `/etc/letsencrypt/renewal-hooks/deploy/` que repita o `chgrp`/`chmod` acima e execute `systemctl restart rportd`.
{{< /hint >}}

## Atrás de um proxy reverso {#behind-a-reverse-proxy}

Se um proxy reverso (Caddy, nginx, um balanceador de carga na nuvem) termina o TLS na frente da API, liste os endereços dele em `trusted_proxies`:

```text
[api]
  ## Proxies reversos (endereços IP ou faixas CIDR) na frente do rportd.
  trusted_proxies = ["127.0.0.1/32"]
```

O `rportd` só obtém o endereço IP do cliente a partir de `X-Forwarded-For` quando a requisição vem de um desses endereços; caso contrário, ele usa o endereço da conexão. O IP é usado para bloqueios de login, o log de auditoria, sessões e pareamento. Sem `trusted_proxies`, todas as requisições parecem vir do proxy, então os logins com falha de um usuário bloqueiam todo mundo. Não liste endereços que não sejam proxies: qualquer pessoa que se conecte a partir deles poderia falsificar o próprio IP.

Defina `base_url` com a URL pública `https://`, para que os links que o servidor gera (pareamento, e-mails) apontem para o proxy. Os clientes também podem alcançar o listener de clientes por meio de um proxy TLS (SSH sobre HTTPS); nesse caso, dê a eles uma URL de servidor `https://`.
