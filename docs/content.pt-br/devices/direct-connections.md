---
title: "Conexões diretas"
weight: 28
slug: direct-connections
source_hash: 7f408a1c67f4037f15a0c71d9ce72e712eb020ce89e7d3ef0bf5ff9a3f146739
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** As conexões diretas precisam da versão 0.52.0 ou posterior do cliente do Procy.
{{< /hint >}}

Esta página é para os administradores de TI e de rede de um local onde um aplicativo web usa conexões diretas. Ela explica o
que são, o que o firewall precisa permitir e o que isso abre.

## Para que servem {#what-they-are-for}

Alguns aplicativos web mostram ou carregam dados que ficam em um computador do seu local: o **dispositivo**. Sem uma conexão
direta, esses dados fazem um desvio por um servidor na internet. Com ela, o navegador de uma pessoa e o dispositivo trocam os
dados diretamente, criptografados de ponta a ponta. Quando os dois estão na mesma rede, os dados não saem dela.
Nesse caso, o navegador pode perguntar uma vez à pessoa se a página pode acessar dispositivos da rede local.

O Procy é o software no dispositivo que torna isso possível. O servidor dele só apresenta o navegador e o dispositivo um ao
outro: repassa uma solicitação curta e a resposta. **Os dados em si nunca passam pelo Procy.**

Quando os dois não conseguem se alcançar diretamente, não há conexão direta, e o navegador fica sabendo depois de 10 a
12 segundos. O aplicativo então usa o outro caminho dele, se tiver um. Pergunte ao fornecedor qual é.

## Você precisa mudar algo? {#do-you-need-to-change-anything}

Muitas vezes, não. O navegador e o dispositivo perguntam a um servidor na internet qual é o endereço externo deles (isso se
chama STUN) e depois enviam pacotes um ao outro de dentro para fora. A maioria dos roteadores deixa as respostas entrarem,
então não é preciso abrir nada.

Isso não funciona quando o roteador ou o firewall usa **outra porta externa para cada destino** (também chamado de NAT
simétrico), o que é comum em redes de empresas. Nesse caso, encaminhe uma porta para o dispositivo, como descrito abaixo.

## O que o firewall precisa permitir {#what-the-firewall-must-let-through}

**Saída**, do dispositivo e dos navegadores:

| De | Destino | Porta | Por quê |
| --- | --- | --- | --- |
| Dispositivo | `connect.procy.sh` | TCP 80 ou 443 | A conexão do dispositivo com o Procy, veja os [requisitos de rede](/docs/hosted/network-requirements/#devices-the-procy-client) |
| Navegadores | `procy.sh` | TCP 443 | A apresentação |
| Dispositivo e navegadores | os servidores STUN das configurações do dispositivo | UDP, normalmente 3478 | Descobrir o endereço externo |
| Dispositivo e navegadores | qualquer um | UDP, qualquer porta | A própria conexão direta |

**Entrada**, somente se você encaminhar uma porta:

| Regra | Valor |
| --- | --- |
| Protocolo | UDP |
| Porta externa | uma porta à sua escolha, por exemplo 7651 |
| Encaminhar para | o endereço interno do dispositivo, a `udp_port` dele |
| Origens permitidas | qualquer endereço: os navegadores podem estar em qualquer lugar |

- O firewall do próprio dispositivo também precisa deixar a porta entrar, veja os [exemplos](#examples).
- A regra também precisa valer para o que o dispositivo **envia** por essa porta: isso tem de sair com o mesmo endereço e a
  mesma porta externos que são encaminhados. A maioria dos roteadores faz isso sozinha para uma porta encaminhada. Em um local
  com vários endereços externos, talvez seja preciso configurar isso explicitamente, com uma regra de NAT de saída (de
  origem) para essa porta.
- Em IPv6 nada é encaminhado. Se o seu firewall bloqueia IPv6 de entrada, você pode abrir a mesma porta UDP para o dispositivo.

## O que a porta aberta expõe {#what-the-open-port-exposes}

- **Ela só responde a conexões anunciadas.** Uma conexão precisa primeiro ser anunciada pelo Procy, com um passe que o
  aplicativo assinou para um único navegador e para este único dispositivo, e que expira em minutos. Qualquer outra coisa que
  chegue à porta não recebe nenhuma resposta, então uma varredura de portas não consegue saber que há algo ali.
- **Ela leva a um único programa.** As configurações do dispositivo definem o único programa local que os navegadores alcançam.
  Nem um navegador, nem o passe do aplicativo, nem o servidor do Procy podem escolher outro programa, porta ou computador.
- **Ela não dá acesso de manutenção.** O acesso remoto ao dispositivo com o Procy usa outra conexão, que o dispositivo abre de
  dentro. As conexões diretas rodam em um processo próprio.
- **Tudo é criptografado** entre o navegador e o dispositivo, e cada um verifica a chave do outro.
- **Os logs** não têm endereços de navegadores, nem passes, nem nenhum dos dados.

O que uma pessoa pode ver ou fazer depende do aplicativo, como sem uma conexão direta.

## As configurações {#the-settings}

Elas ficam na seção `[direct]` do arquivo de configuração do cliente: `/etc/rport/rport.conf` no Linux,
`C:\Program Files\rport\rport.conf` no Windows. O fornecedor do aplicativo informa `target`, `keys` e `stun`.

| Configuração | Padrão | O que faz |
| --- | --- | --- |
| `enabled` | `false` | Ativa as conexões diretas |
| `target` | nenhum, obrigatório | O programa no dispositivo que os navegadores alcançam. Um endereço no próprio dispositivo, por exemplo `127.0.0.1:8090` |
| `keys` | nenhum, obrigatório | As chaves públicas do aplicativo, como `'ID:KEY'`. O dispositivo não deixa ninguém entrar sem um passe assinado com uma delas |
| `stun` | nenhum | Servidores que informam ao dispositivo o endereço externo dele, como `'NAME:PORT'` |
| `udp_port` | qualquer porta livre | A porta do dispositivo para a qual você encaminha. Não definida: nada precisa ser encaminhado |
| `outside_port` | igual a `udp_port` | A porta encaminhada do lado de fora, se for outra |
| `outside_addresses` | o que o servidor STUN vê | Seus endereços IP externos dos quais a porta é encaminhada |
| `program_group` | nenhum | O grupo em que o programa roda, veja [abaixo](#the-programs-access). No Windows, também um usuário |
| `max_browsers` | `16` | O máximo de navegadores conectados ao mesmo tempo |
| `idle` | `'15m'` | Por quanto tempo uma conexão sem uso continua aberta |
| `listen` | `'127.0.0.1:7650'` | Onde os programas do dispositivo consultam as conexões. Somente um endereço no próprio dispositivo |
| `dir` | a pasta `direct` em `data_dir` | Contém a chave do dispositivo e `program.json`, que informa ao programa o endereço e o segredo dele |

Reinicie o cliente depois de uma mudança. Um erro na seção desativa as conexões diretas, e o log do cliente diz o que está
errado. Todo o resto continua funcionando.

**Vários endereços externos ou links de internet:** liste em `outside_addresses` todos os endereços dos quais a porta é
encaminhada. Sem isso, o dispositivo informa só aquele que ele usa para sair, que pode ser diferente do encaminhado.

### O acesso do programa {#the-programs-access}

O programa no dispositivo lê o endereço e o segredo dele em `program.json`. Os administradores podem ler o arquivo. Um programa
que roda como outro usuário ganha acesso com `program_group`. No Linux, a pasta do próprio cliente é fechada para os outros,
então dê aos arquivos uma pasta só deles, aqui para um programa do grupo `example-app`:

```sh
sudo usermod -aG example-app rport
sudo install -d -o rport -g example-app -m 750 /var/lib/procy-direct
```

```toml
  dir = '/var/lib/procy-direct'
  program_group = 'example-app'
```

## Exemplos {#examples}

### Linux {#linux}

Em `/etc/rport/rport.conf`:

```toml
[direct]
  enabled = true
  target = '127.0.0.1:8090'
  keys = ['2026-a:11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo']
  stun = ['stun.example.com:3478']
  udp_port = 7651
  outside_addresses = ['203.0.113.10']
```

Depois, abra a porta no dispositivo e reinicie o cliente:

```sh
sudo ufw allow 7651/udp                                                         # Ubuntu, Debian with ufw
sudo firewall-cmd --permanent --add-port=7651/udp && sudo firewall-cmd --reload # Red Hat and others with firewalld
sudo systemctl restart rport
```

### Windows {#windows}

A mesma seção vai em `C:\Program Files\rport\rport.conf`. Depois, no PowerShell como administrador:

```powershell
New-NetFirewallRule -DisplayName 'Direct connections' -Direction Inbound -Action Allow `
  -Protocol UDP -LocalPort 7651 -Program 'C:\Program Files\rport\rport.exe'
Restart-Service rport
```

### Dois dispositivos atrás de um roteador {#two-devices-behind-one-router}

Cada dispositivo precisa de uma porta externa própria. A porta no dispositivo pode ser a mesma:

| Externo | Encaminhado para | Configurações desse dispositivo |
| --- | --- | --- |
| `203.0.113.10`, UDP 7651 | `10.1.0.2`, UDP 7651 | `udp_port = 7651` |
| `203.0.113.10`, UDP 7652 | `10.1.0.3`, UDP 7651 | `udp_port = 7651` e `outside_port = 7652` |

O aplicativo diz qual dispositivo um navegador deve alcançar. Uma página pode estar conectada a vários ao mesmo tempo.

## Verificar se funciona {#check-that-it-works}

**1. O cliente.** Depois de reiniciar, o log dele (`/var/log/rport/rport.log`, `C:\Program Files\rport\rport.log`) tem uma
linha com `direct:` e `msg=ready`. Se disser `Direct connections are off`, o motivo está ao lado.

**2. A porta encaminhada.** Um scanner de portas não consegue verificá-la, porque a porta não responde. Em vez disso, veja no
dispositivo se os pacotes chegam. No Linux:

```sh
sudo tcpdump -n -i any udp port 7651
```

Depois, envie algo de **fora** da sua rede, por exemplo de um computador com Linux:

```sh
echo test | nc -u -w1 203.0.113.10 7651
```

O pacote precisa aparecer no dispositivo. Não há resposta, e isso está certo.

**3. Uma conexão.** Abra o aplicativo de fora da sua rede e use-o. Depois, liste as conexões no dispositivo:

```sh
S=$(sudo sed -n 's/.*"secret": *"\([^"]*\)".*/\1/p' /var/lib/rport/direct/program.json) # or in your dir
curl -s -H "Authorization: Bearer $S" http://127.0.0.1:7650/v1/connections
```

Uma conexão com `links` acima de 0 está aberta. As que terminaram na última hora também aparecem.

| O que você vê | Motivo provável |
| --- | --- |
| Nenhuma linha com `msg=ready` | `enabled` não é `true`, ou o cliente é anterior à 0.52.0 |
| O pacote de teste não chega | A regra de encaminhamento, ou um firewall antes do dispositivo |
| O pacote chega, mas não há conexão | O firewall do próprio dispositivo, um `outside_port` ou `outside_addresses` errado, ou falta a regra de saída |
| Só funciona de alguns lugares | A outra rede bloqueia UDP. Ali o aplicativo usa o outro caminho dele |

## Para desenvolvedores de um aplicativo {#for-developers-of-an-application}

O aplicativo assina os passes, e as páginas dele usam um pequeno módulo JavaScript. O protocolo, o módulo e o formato dos
passes estão descritos [junto ao código-fonte](https://github.com/pohcee/procy-server/blob/main/share/direct/PROTOCOL.md). Um
administrador da organização no Procy define as chaves do aplicativo e os endereços das páginas dele com a
[API](https://procy.sh/docs/api/): `PUT /organization/direct`.
