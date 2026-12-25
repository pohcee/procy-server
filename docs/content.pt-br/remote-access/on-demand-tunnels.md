---
title: "Túneis sob demanda"
weight: 20
slug: on-demand-tunnels
source_hash: 1feeebd4cc87b42d984cfe49fba34134f5d6378566bb04cf905243437ee89c60
---
{{< toc >}}

O Procy abre [túneis até um dispositivo](/docs/remote-access/managing-tunnels/) somente quando você pede um e os fecha quando ficam ociosos. Esta página explica como isso funciona e do que um servidor auto-hospedado precisa para isso. No Procy hospedado, funciona sem nenhuma configuração: instale o cliente e [crie um túnel](/docs/remote-access/managing-tunnels/).

![Túneis sob demanda: o cliente se conecta ao servidor e aguarda; você solicita um túnel pela API; o servidor abre uma porta e avisa o cliente pela conexão existente; você se conecta a essa porta e chega à porta 22 do cliente](/docs/images/procy-on-demand-tunnel.svg)

## Como funciona {#how-it-works}

1. O cliente se conecta ao servidor e mantém essa única conexão aberta. Ainda não há nenhuma porta aberta no servidor para ele, e nada fica aberto na rede do cliente.
2. Você solicita um túnel na interface web ou pela API.
3. O servidor abre uma porta da sua faixa de túneis e informa ao cliente, pela conexão existente, para qual porta do dispositivo (ou de um host que o dispositivo alcança) encaminhar.
4. Você se conecta à porta do servidor. Somente os endereços da lista de acesso do túnel passam.
5. Quando o túnel fica ocioso pelo tempo limite (5 minutos por padrão), ou quando termina seu tempo de vida fixo, o servidor o fecha e a porta fica livre de novo.

Em comparação com os túneis que o cliente abre ao iniciar (`remotes` no `rport.conf`), os túneis sob demanda não deixam nada exposto enquanto ninguém está trabalhando em um dispositivo, e você escolhe a cada vez quem pode se conectar.

Cada túnel até um dispositivo é uma porta pública, então segue a configuração de [portas públicas](/docs/remote-access/managing-tunnels/#public-ports-in-your-organization) da sua organização. Com as portas desativadas, o servidor não abre nenhuma e responde `ERR_CODE_PUBLIC_PORTS_OFF`. Quando uma lista de IPs é obrigatória, todo túnel precisa de uma lista, e nenhuma entrada pode ser maior que /8 para IPv4 ou /32 para IPv6 (`ERR_CODE_PUBLIC_PORTS_LIST_REQUIRED`, `ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE`). Alterar a lista de um túnel encerra as conexões abertas a partir de endereços que ela não permite mais. O [`procy forward`](/docs/remote-access/connecting-with-procy/) alcança as portas TCP de um dispositivo sem porta pública; UDP precisa de uma.

## Do que um servidor auto-hospedado precisa {#what-a-self-hosted-server-needs}

**Somente auto-hospedado.**

* **A API.** Os túneis são solicitados pela API, então `[api] address` precisa estar definido no `rportd.conf` (a interface web usa a mesma API). Veja o [início rápido](/docs/self-hosting/quick-start/) e [a interface web](/docs/self-hosting/web-ui/).
* **Uma faixa de portas para túneis** na qual os clientes possam ser alcançados a partir de onde você trabalha. `used_ports` em `[server]` define a faixa (padrão `20000-30000`), e `excluded_ports` remove portas dela (padrão `1-1024`). Libere essa faixa no firewall do servidor para os endereços de onde você se conecta.
* **Um host de túneis**, se a API estiver atrás de um proxy reverso que não consegue repassar TCP puro. Defina `[server] tunnel_host` com um nome que chegue diretamente ao `rportd`; os links e comandos de conexão dos túneis passam a usá-lo.

```toml
[server]
  used_ports = ['20000-30000']
  excluded_ports = ['1-1024']
  #tunnel_host = "tunnels.procy.example.com"
```

Verifique o servidor com `curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/status | jq`. A resposta tem um objeto `capabilities` que lista os recursos que esse servidor oferece, por exemplo `"port_tunnels": true` e `"http_proxy_tunnels": false`. A interface web oculta o que não está disponível.

## Conectar um cliente sem túnel {#connect-a-client-without-a-tunnel}

Um cliente instalado pelo instalador do Procy se conecta sem túneis e aguarda. Se você configurar um cliente manualmente, deixe `remotes` sem valor no `rport.conf`, ou inicie-o sem argumento de túnel:

```shell
rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> procy.example.com:8080
```

O cliente aparece como conectado, sem túneis. Abra um quando precisar, como descrito em [gerenciar túneis](/docs/remote-access/managing-tunnels/).

## Executar a API em uma porta privilegiada {#running-the-api-on-a-privileged-port}

**Somente auto-hospedado.** O `rportd` é executado como um usuário sem privilégios, e é recomendável manter assim. Usuários sem privilégios não podem abrir portas abaixo de 1024, mas você pode dar ao binário `rportd` a capacidade de fazer isso:

```shell
sudo setcap CAP_NET_BIND_SERVICE=+eip /usr/local/bin/rportd
```

Agora você pode usar `0.0.0.0:443` como endereço da API. Execute o comando novamente sempre que o binário `rportd` mudar, por exemplo após cada atualização.
