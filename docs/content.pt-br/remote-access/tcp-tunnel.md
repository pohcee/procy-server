---
title: "Um aplicativo através de um túnel"
weight: 12
slug: tcp-tunnel
source_hash: 1ab4ebe3f3cb7ba12ed6753d5b6a0c6e07d1c4726bdd42c4f906eecd667bc94f
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Os túneis entre dispositivos são novidade. Teste primeiro com dados fictícios.
{{< /hint >}}

Este exemplo conecta os terminais de um depósito ao servidor de um aplicativo de gestão mais antigo, um ERP, em outro local, por meio de um [túnel entre dispositivos](/docs/remote-access/tunnels-between-devices/). Os terminais só recebem um novo endereço para o servidor. Os mesmos passos servem para qualquer aplicativo que se comunique com o seu servidor por TCP: um programa e o seu banco de dados, uma máquina e o seu controlador, um aplicativo e o seu servidor de licenças. Esta página trata do que observar com um aplicativo assim; a página geral traz os passos de configuração.

Um túnel transporta qualquer protocolo TCP sem alterá-lo. O aplicativo e o seu servidor não precisam saber do Procy, e o Procy não precisa conhecer o protocolo deles.

Os servidores do Procy repassam esse tráfego criptografado e não veem o conteúdo. O Procy não criptografa as outras duas partes do caminho: dos terminais até o dispositivo de entrada, e do dispositivo de saída até o servidor. Muitos protocolos mais antigos não são criptografados nesses trechos.

{{< hint type=important >}}
**Dados sensíveis no Procy hospedado:** verifique as regras que se aplicam aos seus dados antes de enviar qualquer coisa.
{{< /hint >}}

## Onde colocar os dois dispositivos {#where-to-put-the-two-devices}

* **Dispositivo de saída: o próprio servidor do aplicativo**, com o destino `127.0.0.1:11112` (use a porta do seu servidor). A parte sem criptografia fica então dentro desse servidor.
* **Dispositivo de entrada: no mesmo switch ou VLAN que os terminais.** Os terminais não executam o cliente Procy, então um computador pequeno ao lado deles faz isso.

## Quantos túneis você precisa {#how-many-tunnels-you-need}

{{< anchor "how-many-doors-you-need" >}}

Um túnel vai em um único sentido: não é possível abrir conexões a partir do destino dele de volta para as máquinas da LAN.

| O que o aplicativo faz | Túneis |
| --- | --- |
| Os terminais abrem todas as conexões com o servidor | um, dos terminais até o servidor |
| O servidor também abre conexões com o depósito, por exemplo para imprimir etiquetas | dois: um segundo túnel faz o caminho de volta |

Um protocolo que combina novas portas durante a execução e depois se conecta a elas precisa de um túnel para cada uma dessas portas. Muitos aplicativos permitem fixar essas portas em números definidos.

## Configurar o caminho até o servidor {#set-up-the-way-to-the-server}

1. [Configure um túnel entre dispositivos](/docs/remote-access/tunnels-between-devices/#set-up-a-tunnel-between-devices):

   | Configuração | Exemplo |
   | --- | --- |
   | Dispositivo de entrada, escuta em | `warehouse-gateway`, `192.0.2.20:11112` |
   | Origens permitidas | os terminais, `192.0.2.0/28` |
   | Dispositivo de saída | `erp-gateway` |
   | Destino | `127.0.0.1:11112` |

2. Nos terminais, altere o **host** do servidor para `192.0.2.20` e a **porta** para `11112`. Todo o resto, como nomes de usuário e as configurações do próprio aplicativo, passa sem alteração.
3. No servidor, verifique se ele diferencia os seus clientes pelo endereço IP, por exemplo em uma lista de permissões ou em uma licença por endereço. Agora ele vê o **endereço do dispositivo de saída** para todos os terminais, ou `127.0.0.1` quando o dispositivo de saída é o próprio servidor. Altere as configurações do servidor, se necessário. Vários terminais atrás de um mesmo túnel têm todos esse endereço, e só o que eles enviam os diferencia.
4. Execute o teste de conexão do próprio aplicativo e depois trabalhe com dados fictícios.

Para testar apenas a porta a partir de uma máquina Windows entre as origens permitidas:

```powershell
Test-NetConnection 192.0.2.20 -Port 11112
```

Isso mostra que o dispositivo de entrada responde, não que o servidor responde. Veja a conexão em [atividade dos túneis](/docs/remote-access/tunnel-activity/): `allowed` significa que o dispositivo de saída alcançou o servidor.

## Adicionar o caminho de volta {#add-the-way-back}

Crie um segundo túnel no sentido oposto, aqui para que o servidor imprima em uma impressora de etiquetas no depósito. Agora o dispositivo de entrada é o que está junto ao servidor:

| Configuração | Exemplo |
| --- | --- |
| Dispositivo de entrada, escuta em | `erp-gateway`, `127.0.0.1:11113` |
| Origens permitidas | `127.0.0.1` |
| Dispositivo de saída | `warehouse-gateway` |
| Destino | a impressora de etiquetas, `192.0.2.40:515` |

`127.0.0.1` está certo quando `erp-gateway` é o próprio servidor. Caso contrário, escute no endereço de LAN desse dispositivo e permita o endereço do servidor.

No servidor, defina o host da impressora como `127.0.0.1` e a porta como `11113`. Aqui também o Procy não criptografa o trecho entre o dispositivo de saída `warehouse-gateway` e a impressora.

Agora cada dispositivo é o dispositivo de entrada de um túnel e o dispositivo de saída do outro. O `rport.conf` dele tem as duas partes. Em `erp-gateway`:

```toml
[[doors.exit]]
  # túnel do depósito ao ERP, a partir do dispositivo de entrada warehouse-gateway
  target = '127.0.0.1:11112'
  entry_keys = ['SHA256:<key of warehouse-gateway>']

[[doors.entry]]
  # túnel do ERP à impressora de etiquetas, até o dispositivo de saída warehouse-gateway
  listen = '127.0.0.1:11113'
  target = '192.0.2.40:515'
  exit_key = 'SHA256:<key of warehouse-gateway>'
  sources = ['127.0.0.1/32']
```

Um cliente da versão 0.33.0 também precisa da [seção `[doors]`](/docs/remote-access/tunnels-between-devices/#clients-of-version-0330) acima delas.

Reinicie os dois clientes e verifique se os dois túneis estão `listening`.

## O que esperar {#what-to-expect}

* **Uma conexão aberta termina quando um dos dois dispositivos se reconecta ao Procy.** No Procy hospedado, conte com isso pelo menos uma vez por dia. Se o trabalho interrompido é reenviado depende do aplicativo, então verifique se ele se reconecta e se o que ele envia chega completo.
* **Ainda não há failover.** Não faça de um túnel o único caminho para trabalho urgente.
* **Um firewall no dispositivo de entrada** precisa deixar os terminais entrarem, somente na porta do túnel. Veja [Deixar o dispositivo de entrada escutar](/docs/remote-access/tunnels-between-devices/#5-let-the-entry-device-listen). O dispositivo de saída não precisa de nenhuma porta aberta.
* **Uma porta abaixo de 1024 em um dispositivo de entrada Linux**, por exemplo quando os terminais só conseguem usar a porta padrão do protocolo, precisa de [mais um passo](/docs/remote-access/tunnels-between-devices/#5-let-the-entry-device-listen). Ou deixe o túnel escutar em uma porta mais alta: a porta dele não precisa ser a porta do servidor.

Quando uma conexão falhar, veja [quando uma conexão falha](/docs/remote-access/tunnels-between-devices/#when-a-connection-fails). Se a conexão aparecer como `allowed` em [atividade dos túneis](/docs/remote-access/tunnel-activity/), mas o servidor recusar o aplicativo, verifique as configurações do servidor para o endereço do remetente.
