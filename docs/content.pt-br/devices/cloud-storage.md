---
title: "Armazenamento em nuvem em um dispositivo"
weight: 27
slug: cloud-storage
source_hash: be75e65db2c7f6292dedda55292d2fb237caecb409eb9d6a1a36c5fea1bfd265
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** O armazenamento em nuvem requer a versão 0.44.0 ou mais recente do cliente Procy.
{{< /hint >}}

O [armazenamento em nuvem](/docs/remote-access/cloud-storage/) copia pastas de um dispositivo para um bucket do Google
Cloud Storage e cria unidades na nuvem nele. Ele é configurado no site, mas o dispositivo faz o trabalho, e o
`rport.conf` dele decide o que o site pode configurar. Esta página trata do lado do dispositivo.

Cópias e unidades na nuvem no [armazenamento compartilhado](/docs/remote-access/shared-storage/) da organização
funcionam da mesma forma no dispositivo: para ele, o armazenamento compartilhado é mais um local de armazenamento, com o
id `shared`.

## As configurações {#the-settings}

O armazenamento em nuvem existe nos clientes a partir da 0.44.0. A seção `[storage]` do `rport.conf` o configura. Estes
são os padrões:

```toml
[storage]
  ## On when [remote-commands] is on (its default); with remote commands off, off unless set to true
  #enabled = true
  ## Only these folders (with everything in them) may be copied or used for cloud drives. Not set: any.
  #allowed_paths = []
  ## Only these buckets may be used, exactly as named. Not set: any.
  #allowed_buckets = []
  ## A Google key file, for storage locations with the device's own access
  #google_credentials = ''
  ## The procy program that runs cloud drives, when it isn't next to rport
  #procy_path = ''
  ## Files that one copy transfers at once, 1 to 64
  #max_parallel = 8
```

Reinicie o cliente depois de uma alteração. A seção só pode aparecer uma vez no arquivo; no Linux e no Windows, os
instaladores a colocam antes de `[file-reception]`.

| Configuração | O que faz |
| --- | --- |
| `enabled` | `false` desativa o armazenamento em nuvem: o site não pode configurar nada neste dispositivo. Não definida: ativado, mas desativado quando `[remote-commands] enabled = false` |
| `allowed_paths` | as pastas que as cópias e unidades na nuvem podem usar, com tudo o que há nelas; `\\host\share` para unidades compartilhadas; `Z:` para uma letra |
| `allowed_buckets` | os nomes dos buckets que podem ser usados. Defina-a em dispositivos que usam o próprio acesso ao Google (abaixo) |
| `google_credentials` | um caminho absoluto para um arquivo de chave do Google, para [o acesso do próprio dispositivo](/docs/remote-access/cloud-storage/#3-give-access). Só o caminho é informado ao servidor, nunca o arquivo |
| `procy_path` | um caminho absoluto para o `procy`, se ele não estiver ao lado do cliente |
| `max_parallel` | quantos arquivos uma cópia transfere ao mesmo tempo |

Com os comandos remotos desativados, o armazenamento em nuvem também fica desativado, a menos que `enabled = true`
esteja definido.

Com [o acesso do próprio dispositivo](/docs/remote-access/cloud-storage/#3-give-access), os administradores da
organização podem usar qualquer bucket que a conta do Google do dispositivo alcance. Indique os buckets em
`allowed_buckets`.

Com `allowed_buckets` definido, uma cópia ou unidade na nuvem no [armazenamento compartilhado](/docs/remote-access/shared-storage/)
é recusada, a menos que o bucket do armazenamento compartilhado também esteja na lista. A recusa diz o nome do bucket.
No armazenamento compartilhado, os dispositivos alcançam só as pastas das próprias cópias e unidades, com tokens do
servidor, nunca com o próprio acesso ao Google. Um dispositivo recebe um token para as pastas que só lê e outro para as
pastas em que escreve. Se um deles tiver mais de 10 pastas, ele cobre, em vez disso, a pasta que contém todas elas, como
`devices/<nome do dispositivo>/`.

Um erro na seção, como um caminho relativo, desativa o armazenamento em nuvem. Fora isso, o cliente inicia e funciona
normalmente, e o log dele diz o que está errado.

### Permitir só algumas pastas {#allow-only-some-folders}

```toml
[storage]
  allowed_paths = ['D:\Exports', '\\nas01\exports', 'Z:']
  allowed_buckets = ['example-archive']
```

```toml
[storage]
  allowed_paths = ['/srv/exports', '/mnt/archive']
```

Com isso, uma cópia de `D:\Exports\2026` é permitida, uma cópia de `D:\Finance` não é, e uma unidade na nuvem só pode
usar a letra `Z:`. Um caminho é verificado depois de seguir links simbólicos e `..`.

### O que o dispositivo recusa {#what-the-device-refuses}

O dispositivo verifica cada cópia e unidade na nuvem que o servidor envia. Uma que ele recusa aparece como **Recusado**
no site, com o motivo:

| Recusa | Por quê |
| --- | --- |
| **config**: "Não permitido pela configuração deste dispositivo" | não está em `allowed_paths` nem em `allowed_buckets`, ou é uma pasta ou um item que não é permitido (abaixo) |
| **disabled** | `[storage] enabled = false`, ou a seção tem um erro |
| **unsupported** | uma unidade na nuvem em um dispositivo que não pode executá-la (veja [unidades na nuvem](#cloud-drives)) |
| **invalid** | uma configuração que o dispositivo não consegue usar, como um horário malformado |

Seja o que for que `allowed_paths` diga, o dispositivo também recusa:

* qualquer pasta que seja a pasta de dados do cliente, que guarda as chaves dele, ou que a contenha;
* como pasta de onde uma cópia lê, uma que seja ou contenha a pasta de dados do cliente ou o arquivo de configuração
  dele;
* um caminho que passe por uma junção do Windows ou outro ponto de montagem;
* com `[file-reception] enabled = false`: cópias de download e nos dois sentidos, e unidades na nuvem que não são
  somente leitura. O dispositivo então não recebe nada do armazenamento em nuvem, assim como não recebe arquivos
  enviados a ele;
* como pasta em que uma cópia grava (cópias de download e nos dois sentidos) ou como pasta de uma unidade na nuvem: a
  raiz de um disco, como `C:\` ou `/`, uma pasta protegida contra gravação (abaixo) e uma pasta que seja, esteja dentro
  de ou contenha uma pasta `protected` de [`[file-reception]`](/docs/automation/file-reception/).

As pastas protegidas contra gravação existem sempre, seja o que for que `[file-reception]` diga:

| Sistema | Pastas |
| --- | --- |
| Linux, Unix | `/etc`, `/boot`, `/bin`, `/sbin`, `/lib`, `/lib32`, `/lib64`, `/usr`, `/root`, `/var/spool/cron`, `/var/lib/rport` |
| Windows | a pasta do Windows, `Program Files`, `Program Files (x86)`, `ProgramData\Microsoft\Windows\Start Menu` |

E em todos os sistemas: a pasta de dados do cliente, a pasta do arquivo de configuração dele e, no Windows, a pasta de
instalação do cliente.

## Do que o dispositivo precisa {#what-the-device-needs}

**As cópias** funcionam em todos os sistemas em que o cliente roda. O dispositivo precisa de HTTPS para
`storage.googleapis.com` e, com o próprio acesso, para `oauth2.googleapis.com` (veja
[requisitos de rede](/docs/hosted/network-requirements/#cloud-storage)). As cópias usam a configuração `proxy` de
`[client]` do cliente, ou então o proxy do sistema.

**O armazenamento compartilhado no armazenamento do Procy** tem um limite de tamanho. Enquanto ele está cheio, um
cliente 0.45.0 ou mais recente retém as cópias que enviam e as recomeça sozinho assim que houver espaço. Clientes mais
antigos recebem então acesso somente leitura, e as cópias de envio deles mostram erros até que haja espaço.

Uma cópia de uma unidade compartilhada salva no Procy lê o compartilhamento por conta própria, por SMB, porta 445, a
partir do dispositivo. Se o servidor de arquivos recusar a senha salva, o dispositivo para de tentar, para que a conta
não seja bloqueada, até que a senha da unidade compartilhada seja alterada no Procy, a cópia seja editada ou alguém
clique em **Executar agora**.

### Unidades na nuvem {#cloud-drives}

As unidades na nuvem precisam de Linux em amd64 ou arm64, ou de Windows, e do programa `procy` ao lado do cliente. Os
instaladores para Linux e Windows o colocam ali (veja [procy em um dispositivo](/docs/devices/procy-on-a-device/)). O
cliente inicia um `procy storage drive` para cada unidade na nuvem, e o inicia de novo se ele parar.

* **Linux**: FUSE 3, o pacote `fuse3`. Contêineres muitas vezes não têm `/dev/fuse`, e então nada pode ser montado. O
  cliente roda como o usuário `rport`, então a unidade é do usuário `rport`. Para uma unidade que todas as contas
  vejam, adicione `user_allow_other` a `/etc/fuse.conf`. A pasta da unidade precisa estar vazia, ou ser uma que o
  usuário `rport` possa criar.
* **Windows**: o driver WinFsp, que o instalador adiciona. A unidade pertence ao serviço do cliente (Local System),
  então todas as contas do dispositivo a veem, como uma unidade de rede.

Quando o `procy` não existe ou é antigo demais, a aba Armazenamento em nuvem do dispositivo diz isso, e as cópias
continuam funcionando. Verifique no dispositivo com:

```shell
procy storage capabilities
```

## Onde o dispositivo guarda as coisas {#where-the-device-keeps-things}

Na pasta de dados do cliente (`/var/lib/rport` no Linux, `C:\Program Files\rport\data` no Windows com o instalador):

| Caminho | O que é |
| --- | --- |
| `storage.key` | a chave de segredos do dispositivo, criada na primeira inicialização (legível só pelo cliente). Tokens e senhas do armazenamento em nuvem são selados para ela |
| `storage/copies/<copy id>/` | o índice de cada cópia: o estado em que os dois lados concordaram pela última vez, e os envios em andamento |
| `storage/drives/<drive id>/` | o cache de cada unidade na nuvem, com os arquivos ainda não enviados |

* **Não copie `storage.key` para outro dispositivo.** O cliente nunca a substitui por conta própria. Se ela for
  perdida, o cliente cria uma nova na próxima inicialização, e o servidor envia novos segredos.
* **Excluir o índice de uma cópia** faz a próxima execução comparar os dois lados por completo. Nada que seja igual
  nos dois lados é copiado de novo, e essa execução não exclui nada sem **Continuar** no site.
* **O índice de uma cópia excluída** é guardado por 7 dias, caso a cópia volte.
* **O cache de uma unidade na nuvem** é removido junto com a unidade depois que tudo foi enviado. Se algo não pôde ser
  enviado, o cache fica.

O dispositivo não guarda uma lista das cópias e unidades dele. Depois de uma reinicialização do cliente, elas
recomeçam quando o servidor as envia, logo depois que o cliente se conecta.

* **Quando o cliente para**, as unidades na nuvem têm um segundo para desmontar e são paradas depois de três segundos.
  Os arquivos ainda não enviados ficam no cache e sobem quando a unidade iniciar de novo.
* **Uma conexão perdida** não muda nada: as cópias e unidades continuam e informam o status quando o dispositivo
  voltar.
* **Um servidor Procy sem armazenamento em nuvem** (anterior à 0.44.0, ou com ele desativado): quando o dispositivo se
  conecta a um servidor assim, ele para as cópias e unidades na nuvem e não exclui nada. As cópias mantêm o índice; as
  unidades enviam o que está pendente, por até 10 minutos, depois desmontam e mantêm o cache. Elas recomeçam quando um
  servidor com armazenamento em nuvem as envia.

## Logs {#logs}

O cliente registra o armazenamento em nuvem no log dele (`/var/log/rport/rport.log`,
`C:\Program Files\rport\rport.log`), com `storage` em cada linha. O que o `procy storage drive` registra também está
lá, sob `drive <id>`. A aba Armazenamento em nuvem do dispositivo, no site, mostra os últimos erros de cada cópia e
unidade.

## Desativar {#turn-it-off}

Para impedir que um dispositivo copie qualquer coisa para o armazenamento em nuvem ou crie unidades na nuvem:

```toml
[storage]
  enabled = false
```

Reinicie o cliente. As cópias e unidades na nuvem param. Os arquivos já copiados ficam onde estão, e nada é excluído.
Os arquivos de uma unidade na nuvem que ainda não foram enviados ficam na pasta de cache dela. A aba Armazenamento em
nuvem do dispositivo diz "NAME está com o armazenamento em nuvem desativado na configuração" e mantém as cópias e
unidades dele, caso você o ative de novo.

Para remover uma unidade na nuvem de forma limpa, exclua-a primeiro no site: o dispositivo então envia o que está
pendente antes de remover a unidade.

Clientes anteriores à 0.44.0 não têm armazenamento em nuvem e não precisam de nada.

### Quando o servidor o desativa {#when-the-server-turns-it-off}

Se o armazenamento em nuvem do servidor for desativado, ou o servidor for anterior à 0.44, um dispositivo da 0.44
conectado a ele para todas as cópias e unidades na nuvem, também as que usam o acesso do próprio dispositivo. Nada é
excluído: os índices das cópias e os caches das unidades ficam, com os arquivos ainda não enviados, e tudo recomeça
quando o servidor envia as configurações de novo.
