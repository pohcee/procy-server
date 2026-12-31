---
title: "Requisitos de rede e regras de firewall"
weight: 60
slug: network-requirements
source_hash: 7f59239a2a6d1921228f3b74918d8efec93ae3f7e55a4928eb04472dc025a9f3
---
{{< toc >}}

Esta página lista o que o seu firewall, proxy ou lista de permissões precisa deixar passar para o Procy hospedado em `procy.sh`. Ela é para os
administradores de TI e de rede dos locais onde estão os seus dispositivos e usuários. Se você opera o seu próprio servidor Procy, as
mesmas regras valem, com os nomes e as portas do seu servidor.

Todo o tráfego é **de saída** a partir da sua rede. O Procy nunca precisa de uma porta de entrada nem de redirecionamento de porta do seu lado:
o dispositivo se conecta para fora e mantém a conexão aberta. A única exceção é opcional: para
[conexões diretas](/docs/devices/direct-connections/), um local com um roteador restritivo pode encaminhar uma porta UDP para um dispositivo.

## Dispositivos (o cliente Procy) {#devices-the-procy-client}

Cada dispositivo que executa o cliente precisa de:

| Destino | Porta | Por quê |
| --- | --- | --- |
| `connect.procy.sh` | TCP 80 (ou 443) | A conexão do dispositivo com o Procy (um WebSocket de longa duração). |
| `us-central1.connect.procy.sh` | TCP 80 | Alternativa regional, usada se `connect.procy.sh` estiver inacessível (quando configurado como servidor de fallback). |
| `us-east1.connect.procy.sh` | TCP 80 | Alternativa regional (quando configurado como servidor de fallback). |
| `procy.sh` | TCP 443 | Instalação e atualização do cliente (`https://procy.sh/downloads/...`) e pareamento. |

Durante a instalação, os instaladores para Linux e Windows também consultam `ip-api.com` (TCP 80) para obter a cidade e o país do dispositivo,
e defini-los como [rótulos](/docs/devices/attributes/). Se isso falhar, o dispositivo simplesmente fica sem rótulos de localização.

**Portas 80 e 443:** os clientes normalmente se conectam a `connect.procy.sh:80`. Onde só HTTPS é permitido na saída, defina o
servidor do cliente como `https://connect.procy.sh` (porta 443). O cliente verifica a impressão digital da chave do próprio servidor nos
dois casos, então a porta 80 não é mais fraca na prática.

**Proxies web e inspeção de TLS:** a conexão é um WebSocket. Um proxy precisa permitir o `Upgrade` HTTP para WebSocket
e não pode cortar conexões de longa duração; o cliente se reconecta sozinho depois de um corte, mas cada corte derruba as
sessões em andamento. Se o seu proxy inspeciona TLS, exclua `connect.procy.sh` da inspeção ou use a porta 80.

### Armazenamento em nuvem {#cloud-storage}

Dispositivos com [cópias ou unidades na nuvem](/docs/remote-access/cloud-storage/) acessam o Google por conta própria. O
conteúdo dos arquivos vai diretamente entre o dispositivo e o bucket, sem passar pelo Procy:

| Destino | Porta | Por quê |
| --- | --- | --- |
| `storage.googleapis.com` | TCP 443 | Ler e gravar no bucket. |
| `oauth2.googleapis.com` | TCP 443 | Só para locais de armazenamento com o acesso do próprio dispositivo, ao entrar com o arquivo de chave dele ou com as credenciais do gcloud. |
| `169.254.169.254` | TCP 80 | Só em uma VM do Google Cloud que usa a própria conta de serviço (o servidor de metadados; nunca por um proxy). |
| o servidor de arquivos da unidade compartilhada | TCP 445 | Só para uma cópia de uma unidade compartilhada salva no Procy, que o dispositivo lê por SMB. |

As cópias passam pela configuração de proxy do cliente (`[client] proxy`), se houver uma. Se o seu proxy inspeciona TLS,
exclua `storage.googleapis.com` da inspeção.

## Pessoas que usam a interface web e o procy {#people-using-the-web-interface-and-procy}

Os computadores das pessoas que gerenciam os dispositivos precisam de:

| Destino | Porta | Por quê |
| --- | --- | --- |
| `procy.sh` | TCP 443 | A interface web, a API, esta documentação e os comandos `procy`. |
| `accounts.google.com` | TCP 443 | Só ao entrar com Google. |
| `login.microsoftonline.com` | TCP 443 | Só ao entrar com Microsoft. |
| `usc1-1.connect.procy.sh`, `use1-1.connect.procy.sh` | TCP 20000–30000 | Só para túneis de porta (veja abaixo). |
| `storage.googleapis.com` | TCP 443 | Só para o [armazenamento compartilhado](/docs/remote-access/shared-storage/) como unidade (`procy mount shared`): os arquivos dele vão diretamente entre o computador e o Google. |

A interface web e os [comandos `procy`](/docs/remote-access/connecting-with-procy/) (`procy forward`,
`procy connect`, `procy ssh`, `scp`, `rsync`, `sshfs` e `rdp`) só precisam da porta de saída 443. Eles funcionam através de um
proxy HTTPS que permita WebSockets; veja [proxies](/docs/remote-access/connecting-with-procy/#proxies).

As portas 20000–30000 só são necessárias para [túneis de porta](/docs/remote-access/managing-tunnels/): um túnel abre no
servidor que mantém o dispositivo, em uma porta dessa faixa; o link do túnel mostra qual. Ao abrir um túnel, você pode restringi-lo
ao seu próprio endereço (a lista de acesso do túnel). Faça isso para tudo o que for sensível.

Se a sua organização está com as [portas públicas](/docs/hosted/organizations/#public-ports) desativadas, ninguém precisa dessa faixa: não
há túneis de porta, e tudo passa pela porta 443. UDP para um dispositivo é a única coisa que precisa de um túnel de porta.

Isto se refere aos computadores das pessoas. Os próprios dispositivos continuam se conectando como descrito
[acima](#devices-the-procy-client), na porta 80 ou 443.

## Conexões diretas {#direct-connections}

As [conexões diretas](/docs/devices/direct-connections/) vão direto entre dois dispositivos, ou entre o computador ou o navegador de
uma pessoa e um dispositivo, sem passar pelo Procy. Elas são opcionais e ficam desativadas, a menos que um administrador da sua
organização as ative para um túnel ou para o `procy`. Nesse caso, as duas pontas também precisam, de saída:

| Destino | Porta | Por quê |
| --- | --- | --- |
| `us-central1.connect.procy.sh`, `us-east1.connect.procy.sh` | UDP 3478 | Descobrir o próprio endereço externo (STUN). Não transporta dados. |
| a outra ponta, ou seja, qualquer endereço | UDP, qualquer porta | A própria conexão, criptografada de ponta a ponta. |

Onde isso não é permitido, ou os roteadores das duas pontas são restritivos, uma porta UDP pode ser
[encaminhada para o dispositivo](/docs/devices/direct-connections/#forward-a-port). Sem um caminho direto, os túneis entre dispositivos
e o `procy` podem passar pelo Procy, como sempre.

## Se o seu firewall só permite endereços IP {#if-your-firewall-allows-ip-addresses-only}

Prefira regras por nome de host: os endereços podem mudar quando o Procy adicionar regiões. Se o seu equipamento só consegue permitir
endereços, estes são os atuais:

| Nome | Endereço |
| --- | --- |
| `connect.procy.sh`, `procy.sh` | `34.149.36.189` (balanceador de carga global do Google; um único endereço no mundo todo) |
| `us-central1.connect.procy.sh`, `usc1-1.connect.procy.sh` | `35.232.37.46` |
| `us-east1.connect.procy.sh`, `use1-1.connect.procy.sh` | `34.26.223.147` |

Esses endereços são estáticos. Consulte esta página quando um dispositivo parar de se conectar depois de uma mudança no firewall.

## E-mails do Procy {#email-from-procy}

Os e-mails de cadastro, convite e notificação vêm de `procy@procy.sh` pelo Google Workspace (SPF, DKIM e
DMARC estão configurados para `procy.sh`). Se o seu filtro de e-mail os retiver, libere esse remetente. Perguntas vão para
[support@procy.sh](mailto:support@procy.sh); relatórios de segurança para [security@procy.sh](mailto:security@procy.sh).

## Testar a partir de um dispositivo {#checking-from-a-device}

Na rede do dispositivo:

```sh
# Linux / macOS: um 404 significa que a conexão funciona (o servidor responde a requisições web comuns com 404).
curl -s -o /dev/null -w '%{http_code}\n' http://connect.procy.sh/
curl -s -o /dev/null -w '%{http_code}\n' https://connect.procy.sh/
```

```powershell
# Windows
Test-NetConnection connect.procy.sh -Port 80
Test-NetConnection connect.procy.sh -Port 443
```

Se esses testes falharem enquanto outros sites funcionam, o seu firewall ou proxy está bloqueando o Procy: libere os destinos acima.
