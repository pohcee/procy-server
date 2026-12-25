---
title: "procy em um dispositivo: gerenciar o cliente Procy"
weight: 25
slug: procy-on-a-device
source_hash: ad645f2b64741c3d4720aa09f6efbee97b152be057b8a5116180e0443a3d8456
---
{{< toc >}}

O `procy` é um único programa para duas tarefas. As pessoas o usam para [se conectar a dispositivos](/docs/remote-access/connecting-with-procy/).
Em um dispositivo, o mesmo `procy` gerencia o cliente Procy com `procy service`: mostra se o cliente está rodando, inicia
e para o cliente, mostra o log dele e o atualiza. O cliente em si continua sendo um programa e um serviço próprios, `rport`, com os
mesmos arquivos de antes.

Os arquivos compactados e os instaladores do cliente que incluem o `procy` o colocam ao lado do cliente:

| | Linux | Windows |
| --- | --- | --- |
| Instalador (pareamento) | `/usr/local/bin/procy` | `C:\Program Files\rport\procy.exe`, adicionado ao `PATH` do sistema |
| Pacote deb ou rpm | `/usr/bin/procy` | |
| MSI | | `C:\Program Files\rport\procy.exe`, adicionado ao `PATH` do sistema |

Uma [atualização do cliente](/docs/devices/client-pairing/#updating-clients) instala ou atualiza o `procy` junto com o
cliente e reverte os dois juntos. Um dispositivo instalado antes da chegada do `procy` o recebe na próxima atualização e
continua funcionando do mesmo jeito até lá. Se `/usr/local/bin/procy` já for outro programa, o instalador e a
atualização o deixam como está e avisam; o cliente é instalado ou atualizado mesmo assim.

No macOS e no FreeBSD não há instalador: o arquivo compactado do cliente tem o `procy` ao lado do `rport`, e você copia os dois manualmente
(veja [Adicionar um dispositivo](/docs/devices/install-and-run-a-client/#by-hand-macos-and-other-systems)).

Para verificar se um dispositivo o tem, execute `procy service status`. Se o `procy` não for encontrado, ou não tiver o comando `service`,
o dispositivo ainda não o tem: [atualize o cliente](/docs/devices/client-pairing/#updating-clients)
ou use os comandos de [Sem o procy](#without-procy).

## Instalar o procy não transforma um computador em dispositivo {#installing-procy-doesnt-make-a-device}

Instalar o `procy` e entrar no Procy nunca transformam um computador em dispositivo e nunca permitem que alguém o acesse. Só
o pareamento faz isso: o comando de instalação de **Dispositivos → Adicionar dispositivo**, que grava a configuração do cliente com
as credenciais do dispositivo e inicia o cliente.

## Três chaves {#three-switches}

Todo computador com o `procy` tem três chaves:

| Chave | O que significa | Em um notebook depois de `procy login` | Em um dispositivo depois do pareamento |
| --- | --- | --- | --- |
| **Connect out** (conectar-se para fora) | Usar serviços em outros dispositivos | Ligada | Desligada, até alguém entrar |
| **Accept connections** (aceitar conexões) | Deixar o Procy alcançar serviços neste computador | Desligada | Ligada |
| **Be managed** (ser gerenciado) | Comandos remotos, scripts e recepção de arquivos | Desligada | Conforme escolhido nas [opções do instalador](/docs/devices/install-and-run-a-client/#installer-options) |

- **Connect out** fica ligada para um usuário que entrou com `procy login` ou que usa um token de API. Ela é por usuário: se
  uma pessoa entra em um dispositivo, ela fica ligada só para essa pessoa.
- **Accept connections** fica ligada quando o cliente está pareado e rodando. `tunnel_allowed` na seção `[client]` do
  `rport.conf` limita quais serviços o Procy pode alcançar.
- **Be managed** fica ligada quando o dispositivo está pareado e pelo menos um entre comandos remotos (`[remote-commands]`), scripts
  remotos (`[remote-scripts]`) ou recepção de arquivos (`[file-reception]`) está ativado no `rport.conf`. Para alterá-los, edite o
  `rport.conf` e execute `procy service restart`.

Accept connections pode estar ligada enquanto Be managed está desligada.

### Ver as chaves {#see-the-switches}

```text
$ sudo "$(command -v procy)" status --switches
This computer: erp-gateway
  Connect out          off   Nobody is signed in to Procy here.
  Accept connections   on    Device erp-gateway on connect.procy.sh. The client is running.
                             Only these services: 127.0.0.1:22, 127.0.0.1:11112
  Be managed           on    Commands on, scripts off, file reception on.
Client: rport 0.31.0 (/usr/local/bin/rport, systemd). Last update: success, 0.30.3 to 0.31.0, 2026-12-20 10:04 UTC.
```

Em um notebook onde alguém entrou:

```text
$ procy status --switches
This computer: alex-laptop
  Connect out          on    Signed in to procy.sh as alex (Example Org) until 2027-01-18.
  Accept connections   off   This computer isn't a device. Pairing makes it one.
  Be managed           off   This computer isn't a device.
```

`procy status` sem `--switches` imprime o mesmo que imprimia antes. `procy service` e `procy status --switches` também
funcionam na versão Bash do `procy` no computador de uma pessoa, que executa o programa `procy` por ela. No Linux, um usuário comum não consegue ler
o `rport.conf`: sem `sudo`, `procy status --switches` mostra se o cliente está rodando e diz para executá-lo com `sudo`
para ver os detalhes. O exemplo passa ao `sudo` o caminho completo, porque em alguns sistemas ele não procura em `/usr/local/bin`. `--json` imprime o mesmo em JSON.
Nenhum dos dois jamais mostra a senha do cliente.

### O que o próprio cliente informa {#what-the-client-says-itself}

`rport --print-switches` imprime as duas últimas chaves em JSON e sai. Ele só lê o arquivo de configuração: não
se conecta e não altera nada.

```shell
sudo rport --print-switches -c /etc/rport/rport.conf
```

No Windows:

```powershell
& 'C:\Program Files\rport\rport.exe' --print-switches -c 'C:\Program Files\rport\rport.conf'
```

```json
{
  "v": 1,
  "accept_connections": {
    "on": true,
    "device": {
      "id": "",
      "name": "erp-gateway",
      "server": "https://connect.procy.sh"
    },
    "tunnel_allowed": ["127.0.0.1:22", "127.0.0.1:11112"],
    "accept_from_server": null,
    "accept_people": null
  },
  "be_managed": {
    "on": true,
    "commands": true,
    "scripts": false,
    "file_reception": true
  },
  "client": {
    "version": "0.32.0"
  }
}
```

- `v` é a versão do formato.
- Um `id` ou `name` vazio significa que o cliente usa o ID ou o nome de host do sistema.
- `tunnel_allowed` é `null` quando todos os serviços são permitidos.
- `accept_from_server` e `accept_people` são `null` quando o `rport.conf` não os define, o que aceita os dois.

O cliente grava o mesmo JSON em `switches.json` no diretório de dados dele toda vez que inicia (`/var/lib/rport` no
Linux, `C:\Program Files\rport\data` no Windows quando instalado com o instalador). Depois de uma alteração no `rport.conf`,
reinicie o cliente.

Todos os usuários do dispositivo podem ler o arquivo, se conseguirem abrir o diretório de dados. Alguns sistemas Linux criam esse
diretório só para o usuário do cliente; neles, a leitura ainda precisa de `sudo`. O arquivo nunca contém uma senha ou outra
credencial. Se o cliente não conseguir gravá-lo, ele registra isso no log e funciona normalmente. Clientes mais antigos não o gravam.

## procy service {#procy-service}

```shell
procy service status [--json]
procy service start | stop | restart [--yes]
procy service logs [-f] [-n LINES]
procy service install --pairing-code CODE --server URL [-- INSTALLER FLAGS]
procy service install --config FILE
procy service update [--unstable] [--server URL] [--wait | --no-wait] [-- UPDATE SCRIPT FLAGS]
procy service update --status [--json]
procy service uninstall [--server URL] [--yes]
```

| Comando | O que faz |
| --- | --- |
| `status` | A versão do cliente, o caminho, o gerenciador de serviços, se ele está rodando, o arquivo de configuração e o resultado da última atualização. |
| `start`, `stop`, `restart` | Inicia, para ou reinicia o cliente com o gerenciador de serviços do sistema e verifica se ele então está rodando ou parado. |
| `logs` | O log do cliente: o `log_file` do `rport.conf` ou, se não houver, o journal do systemd. `-f` o acompanha, `-n` define o número de linhas. |
| `install --pairing-code` | Baixa e executa o instalador de um código de pareamento, como faz o comando de **Adicionar dispositivo**. As flags dele vão depois de `--`. |
| `install --config` | Para um cliente instalado manualmente: registra e inicia o serviço para um `rport.conf` pareado. |
| `update` | Executa o [script de atualização](/docs/devices/client-pairing/#updating-clients) como faz o **Client update**. As flags dele vão depois de `--`; `--unstable` para o canal instável. Em um terminal ele espera o resultado; a partir de um script, só com `--wait`. `--no-wait` nunca espera. |
| `update --status` | O resultado da última atualização: `success`, `rolled_back`, `rollback_failed` ou `running`, com versões e horários. |
| `uninstall` | Remove o cliente, como faz a desinstalação do instalador. O login de uma pessoa permanece. Ele pergunta antes; `--yes` responde à pergunta. |

`--config FILE` serve para um arquivo de configuração em outro lugar. Funciona com `status`, `logs` e `install`; os outros
comandos sempre usam o serviço instalado.

`status`, `logs` (onde o log pode ser lido) e `update --status` funcionam como usuário comum. Os outros precisam de root ou de um
administrador. No Linux, no macOS e no FreeBSD, executado a partir de um terminal sem `sudo`, o `procy` se executa de novo com `sudo` e
avisa; a partir de um script, ele imprime o comando a executar e sai com 1. No Windows, ele pede elevação em um terminal;
a partir de um script, execute-o em um terminal aberto como administrador.

Em um sistema sem `sudo`, o `procy` imprime o comando a executar como root.

`procy service update` e, no Linux, `procy service uninstall` precisam saber qual é o seu servidor. Eles usam `--server` ou o endereço que o instalador ou a última atualização
salvou em `procy.json`. Um dispositivo instalado antes da chegada do `procy` não tem `procy.json` até a primeira atualização; até
lá, adicione `--server https://procy.sh` (ou o endereço do seu próprio servidor). Use `https`: com `http` simples, qualquer pessoa no
caminho pode alterar o script que depois roda como administrador, e o `procy` avisa sobre isso.

Se você mesmo digitar `sudo procy`: no RHEL, no Rocky e em outros sistemas cujo `sudo` não procura em `/usr/local/bin`, ele
diz "command not found". Use `sudo "$(command -v procy)"` nesses sistemas.

O macOS e o FreeBSD ainda não têm instalador nem script de atualização: neles, `install --pairing-code` e `update` avisam isso e
saem com 1. `install --config` e os outros comandos funcionam.

### Pelo próprio Procy {#over-procy-itself}

Você pode estar conectado ao dispositivo pelo mesmo cliente que está parando, por exemplo com `procy ssh` ou como comando
remoto. O `procy` cuida disso:

- **`restart`** roda em segundo plano. A sua conexão cai, mas o cliente é iniciado de novo. Conecte-se outra vez e
  consulte `procy service status`.
- **`stop` e `uninstall`** deixam o dispositivo offline, e ninguém consegue trazê-lo de volta pelo Procy. Pela própria
  conexão do cliente, o `procy` avisa isso e pergunta antes; a partir de um script, não altera nada sem `--yes`. Depois, termina em
  segundo plano.

O `procy` reconhece um comando remoto e uma sessão SSH que chegam pelo cliente deste dispositivo. Ele não consegue reconhecer uma
conexão que chega ao dispositivo por outro dispositivo. Em uma sessão de área de trabalho remota no Windows, ele não tem como saber, então
sempre pergunta.

### Desinstalar no Windows {#uninstalling-on-windows}

`procy service uninstall` remove um cliente que o instalador (pareamento) configurou. Remova um instalado pelo MSI em
**Configurações → Aplicativos**; o `procy` avisa isso. O Windows não consegue excluir um programa enquanto ele está rodando, então o `procy` executa a desinstalação a partir
de uma cópia de si mesmo em uma pasta dentro de `C:\Windows\Temp`, que só administradores podem abrir. O Windows exclui essa cópia na
próxima reinicialização.

### Códigos de saída {#exit-codes}

| Código | Significado |
| --- | --- |
| 0 | Concluído. Para `update --status`: a última atualização deu certo |
| 1 | Erro |
| 2 | Uso incorreto |
| 10 | Uma atualização está em andamento |
| 11 | A atualização foi revertida: a versão antiga voltou a rodar |
| 12 | A atualização falhou, e a reversão também |
| 13 | Nenhuma atualização registrada |

`procy service update` também termina com 11 e 12 quando espera o resultado.

## Duas identidades {#two-identities}

Um dispositivo tem dois tipos de credenciais, e o `procy` nunca usa uma no lugar da outra:

| | O login da pessoa | A credencial do dispositivo |
| --- | --- | --- |
| Criado por | `procy login` | Pareamento |
| Fica em | `~/.config/procy` (Windows: `%APPDATA%\Procy`) desse usuário | `/etc/rport/rport.conf` (Windows: `C:\Program Files\rport\rport.conf`) |
| Concede | O que a pessoa pode fazer, até expirar | Apenas a conexão deste dispositivo com o servidor |

- `procy service` e `procy status` nunca enviam a credencial do dispositivo a lugar nenhum e nunca a imprimem.
- `procy login` nunca grava em `/etc/rport` nem em `C:\Program Files\rport` e se recusa a rodar com a conta própria do
  cliente (`rport`, ou Local System no Windows).
- Executado como root, `procy service` só pega o endereço do servidor da própria linha de comando, de `/etc/rport/procy.json` ou do
  `rport.conf`, nunca do login ou do ambiente de um usuário.

O `procy.json` (`/etc/rport/procy.json`, `C:\Program Files\rport\procy.json`) guarda o endereço de pareamento e onde o
`procy` foi instalado. Ele nunca guarda uma credencial.

## O Windows não precisa de SSH {#windows-needs-no-ssh}

Nada no instalador, na atualização, no MSI ou no `procy service` pede SSH ou o instala. A área de trabalho remota funciona
sem ele.

## Sem o procy {#without-procy}

Em um dispositivo sem o `procy`, as mesmas tarefas funcionam como antes:

| Tarefa | Linux | Windows |
| --- | --- | --- |
| Status | `systemctl status rport` | `Get-Service rport` |
| Reiniciar | `sudo systemctl restart rport` | `Restart-Service rport` (como administrador) |
| Log | `/var/log/rport/rport.log` | `C:\Program Files\rport\rport.log` |
| Atualizar | [o script de atualização](/docs/devices/client-pairing/#updating-clients) | [o script de atualização](/docs/devices/client-pairing/#updating-clients) |
| Última atualização | `/var/lib/rport-update/status.json` | `C:\Program Files\rport\update\status.json` |

No Linux sem systemd, use `sudo rc-service rport restart` (OpenRC) ou `sudo service rport restart`.
