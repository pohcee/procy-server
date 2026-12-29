---
title: "Armazenamento em nuvem"
weight: 8
slug: cloud-storage
source_hash: 857f04d41eae580312cb3401fce77945e1f241e7a897bb1013985be8c9f17628
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** O armazenamento em nuvem é novidade. Ele requer a versão 0.44.0 ou mais recente do cliente Procy no
dispositivo e, se você mesmo hospeda o servidor Procy, também do servidor. Mantenha um backup dos arquivos importantes e
[nos avise](https://github.com/pohcee/procy-server/issues) se algo der errado.
{{< /hint >}}

O armazenamento em nuvem conecta um dispositivo a um bucket do seu próprio Google Cloud Storage. Ele faz duas coisas:

* **Cópias.** Copie uma pasta de um dispositivo, ou uma unidade compartilhada na rede dele, para um bucket. Em um
  sentido, ou nos dois sentidos com exclusões. As cópias são executadas de forma agendada, e a primeira pode ser muito
  grande.
* **Unidades na nuvem.** Crie no dispositivo uma letra de unidade ou uma pasta cujo conteúdo é um bucket. Os programas
  do dispositivo abrem e salvam arquivos ali como em um disco local. Um cache no disco do dispositivo mantém o
  salvamento rápido.

As duas coisas são configuradas no site, na aba **Arquivos → Armazenamento em nuvem** do dispositivo. O dispositivo faz o trabalho. Para
dar as mesmas cópias e unidades na nuvem a muitos dispositivos de uma vez, use um [perfil de dispositivos](/docs/devices/device-profiles/#cloud-storage).

Para copiar os backups que um dispositivo já faz, e manter um por semana, veja [backups](/docs/devices/backups/). Uma
cópia mantém uma pasta inteira em sincronia com o bucket; um backup copia só o backup mais recente de uma pasta, em um
agendamento, e os dispositivos não podem excluir nada ali.

Para um só lugar de armazenamento que todos os locais físicos e pessoas da organização compartilham, e que as pessoas
também abrem como unidade no próprio computador, veja [armazenamento compartilhado](/docs/remote-access/shared-storage/).
Cópias e unidades na nuvem também podem ir para ele.

## Para onde vão os seus arquivos {#where-your-files-go}

```text
 site                                                         Google Cloud
┌───────────────────────────────────────────┐               ┌───────────────────┐
│ device: Procy client ── folder / NAS      │ ── HTTPS ───▶ │ your bucket       │
│           └─ cloud drive (Z:)             │ ◀── direct ──▶│                   │
└─────────────▲─────────────────────────────┘               └───────────────────┘
              │ settings, short-lived access, status
       ┌──────┴──────┐
       │ Procy       │  never receives file contents
       └─────────────┘
```

O conteúdo dos arquivos vai diretamente entre o seu dispositivo e o seu bucket do Google Cloud Storage; os servidores do
Procy nunca o recebem. O Procy guarda o nome do bucket, as configurações, o status que o dispositivo informa, os
caminhos de arquivos nas mensagens de erro e, se você quiser, a chave da conta de serviço, criptografada.

Assim, uma primeira cópia grande corre na velocidade da própria conexão de internet do local e não conta para a sua
transferência no Procy. O Google cobra o bucket de você.

## Nomes {#names}

| Nome | O que é |
| --- | --- |
| **Local de armazenamento** | um bucket, com uma pasta opcional dentro dele, e como os dispositivos o acessam. Configurado uma vez para a organização |
| **Cópia** | uma pasta ou unidade compartilhada de um dispositivo, copiada de forma agendada para uma pasta de um local de armazenamento |
| **Unidade na nuvem** | uma pasta de um local de armazenamento que aparece como unidade ou pasta em um dispositivo |
| **Local só de adição** | um local de armazenamento em que os dispositivos podem adicionar e ler arquivos, mas nunca alterar nem excluir um arquivo. Os [backups](/docs/devices/backups/) precisam de um |

## Configurar um bucket {#set-up-a-bucket}

Você precisa de um projeto do Google Cloud com faturamento e do comando
[`gcloud`](https://cloud.google.com/sdk/docs/install). O Procy não cria buckets. Os exemplos usam o projeto
`example-project` e o bucket `example-archive`.

### 1. Criar o bucket {#1-create-the-bucket}

```shell
gcloud storage buckets create gs://example-archive --project=example-project \
  --location=europe-west1 --uniform-bucket-level-access
```

Escolha um local perto dos seus dispositivos: o tráfego entre regiões, e para a internet, custa mais.

### 2. Guardar os arquivos excluídos por um tempo {#2-keep-deleted-files-for-a-while}

Uma cópia nos dois sentidos, uma cópia com **Espelhar** e uma unidade na nuvem excluem arquivos no bucket quando eles
são excluídos no dispositivo. Garanta que um erro possa ser desfeito:

* A **exclusão reversível** (soft delete) guarda os arquivos excluídos por alguns dias. O Google a ativa nos buckets
  novos, por 7 dias, a menos que a sua organização tenha mudado isso. Para defini-la você mesmo:

  ```shell
  gcloud storage buckets update gs://example-archive --soft-delete-duration=14d
  ```

* O **controle de versões de objetos** (object versioning) também guarda as versões que um arquivo tinha antes de ser
  substituído. Adicione uma regra de ciclo de vida que exclua as versões antigas depois de algum tempo, ou elas ficam
  guardadas, e cobradas, para sempre.

  ```shell
  gcloud storage buckets update gs://example-archive --versioning
  ```

**Verificar acesso**, no site, mostra por quanto tempo os arquivos excluídos podem ser recuperados.

### 3. Dar acesso {#3-give-access}

Escolha como os dispositivos acessam o bucket. Não é possível misturar as formas em um local de armazenamento, mas
você pode ter vários locais para o mesmo bucket.

| Acesso | O Procy guarda | O dispositivo recebe |
| --- | --- | --- |
| **Chave de conta de serviço** (o padrão) | a chave, criptografada no [cofre](/docs/automation/vault/) da organização | só tokens que duram uma hora e funcionam só neste bucket e nesta pasta |
| **A conta Google do Procy** | nada secreto: você dá à própria conta Google do Procy acesso ao bucket | os mesmos tokens curtos que com uma chave |
| **O acesso do próprio dispositivo** | nada secreto | nada do Procy: ele usa credenciais do Google que já estão nele |

**Com uma chave de conta de serviço**, crie uma conta de serviço, dê a ela acesso ao bucket e crie uma chave:

```shell
gcloud iam service-accounts create procy-storage --project=example-project \
  --display-name="Procy cloud storage"

gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com \
  --role=roles/storage.objectUser

# Optional: lets Check access read the bucket's soft delete setting
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com \
  --role=roles/storage.legacyBucketReader

gcloud iam service-accounts keys create procy-storage.json \
  --iam-account=procy-storage@example-project.iam.gserviceaccount.com
```

Dê o papel no bucket, não no projeto, para que a chave abra só este bucket. Envie `procy-storage.json` no próximo passo
e depois exclua o arquivo. Se a sua organização não permite chaves de contas de serviço, use a conta Google do Procy
ou o acesso do próprio dispositivo.

**Com a conta Google do Procy**, você não guarda nenhuma chave. O site só mostra esta opção quando o servidor a oferece.
Ele mostra o e-mail da conta e os comandos a executar, com o seu bucket e a sua organização já preenchidos:

```shell
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:<Procy's account> --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:<Procy's account> --role=roles/storage.legacyBucketReader
gcloud storage buckets update gs://example-archive --update-labels=procy-organization=<organization id>
```

A conta do Procy é a mesma para todas as organizações. Por isso, o bucket precisa ter o rótulo
`procy-organization=<organization id>`, que diz que ele pertence à sua organização: nenhuma outra organização pode usar
o seu bucket pelo Procy. O Procy lê o rótulo antes de adicionar o local, e antes de dar um novo acesso a um dispositivo.
Veja [acesso sem chave](/docs/devices/backups/#access-without-a-key).

**Com o acesso do próprio dispositivo**, o dispositivo usa, nesta ordem:

1. o arquivo de chave em `google_credentials` das [configurações `[storage]`](/docs/devices/cloud-storage/) dele;
2. o arquivo indicado pela variável de ambiente `GOOGLE_APPLICATION_CREDENTIALS` do cliente Procy;
3. as credenciais padrão de aplicativo do gcloud (`gcloud auth application-default login`) da conta com que o cliente é
   executado;
4. em uma VM do Google Cloud, a conta de serviço da VM. A VM precisa do escopo de acesso ao armazenamento "Read Write"
   ou "Full".

Dê a essa conta `roles/storage.objectUser` no bucket, ou `roles/storage.objectViewer` se ela só baixar arquivos. O
Procy não consegue verificar esse acesso para você: cada cópia e unidade na nuvem mostra o que o dispositivo encontrou.

{{< hint type=warning >}}
**O acesso do próprio dispositivo empresta a identidade do Google dele aos seus administradores.** Os administradores
da organização podem configurar no dispositivo uma cópia ou unidade na nuvem para qualquer bucket que a conta do
dispositivo alcance, não só para os que você tinha em mente. Limite isso com `allowed_buckets` nas
[configurações `[storage]`](/docs/devices/cloud-storage/#the-settings) do dispositivo, e dê à conta do dispositivo papéis
somente nos buckets de que ele precisa.
{{< /hint >}}

### 4. Adicionar o local de armazenamento {#4-add-the-storage-location}

**Configurações → Armazenamento em nuvem → Adicionar local**. Informe:

* **Nome**, como "Arquivo morto".
* **Bucket**: o nome dele, `example-archive`.
* **Pasta no bucket** (opcional): os dispositivos só veem esta pasta, como `procy/`. Deixe vazio para o bucket inteiro.
* **Acesso**: envie o arquivo da chave, escolha a conta Google do Procy ou escolha o acesso do próprio dispositivo.
* **Os dispositivos só podem adicionar arquivos** (opcional): veja [locais só de adição](#add-only-locations).

A chave nunca mais é exibida. Para substituí-la, envie uma nova. Com uma chave ou com a conta Google do Procy, o Procy
então verifica o acesso: ele lista a pasta, grava e exclui nela um arquivo de 1 byte `.procy-check-…` e lê a
configuração de exclusão reversível do bucket. Ele mostra quais dessas operações funcionaram. **Verificar acesso**, no
menu do local, faz isso de novo.

Alterar o bucket ou a pasta de um local, e excluí-lo, é recusado enquanto cópias ou unidades na nuvem o usarem. A
mensagem as lista.

**Um local de armazenamento é a fronteira entre locais físicos.** Todo dispositivo com uma cópia ou unidade na nuvem em
um local de armazenamento pode ler e gravar tudo o que está na pasta do local, não só a pasta da própria cópia: os
tokens que o Procy cria são limitados ao bucket e à pasta do local. Dispositivos que só baixam arquivos ou só têm
unidades somente leitura nele recebem acesso somente leitura. Para manter locais físicos ou departamentos separados, dê
a cada um o próprio local de armazenamento, com a própria pasta (ou bucket), como `site-1/` e `site-2/`. Em um [local só
de adição](#add-only-locations), cada item alcança apenas a própria pasta.

### Locais só de adição {#add-only-locations}

Com **Os dispositivos só podem adicionar arquivos**, os dispositivos recebem um acesso que pode adicionar arquivos e
lê-los, mas nunca alterar nem excluir um arquivo. Um dispositivo invadido não pode estragar o que já está no bucket.
Funciona com uma chave e com a conta Google do Procy, não com o acesso do próprio dispositivo.

Os [backups](/docs/devices/backups/) precisam de um local assim. Além dos backups, ele só aceita cópias de envio com
**Manter**, cópias de download e unidades somente leitura. Cópias que excluem ou alteram arquivos no bucket, e unidades
que gravam, não podem usá-lo. **Verificar acesso** também tenta excluir o arquivo de teste com o acesso de um
dispositivo: **Os dispositivos não podem excluir arquivos, como deve ser** é o resultado bom.

Em um local só de adição, cada cópia, unidade na nuvem ou backup tem acesso apenas à própria pasta, não ao local
inteiro. Assim, os dispositivos podem compartilhar o local sem ler os backups uns dos outros. Um item cuja pasta é o
topo do local ainda alcança o local inteiro: dê a cada um uma pasta própria.

Um local só de adição não pode compartilhar a pasta com outro local de armazenamento da organização no mesmo bucket: nem
a mesma pasta, nem uma dentro dela, nem uma em volta dela. O [armazenamento
compartilhado](/docs/remote-access/shared-storage/) não pode ficar em um local só de adição.

## Cópias {#copies}

Abra o dispositivo, a aba **Arquivos → Armazenamento em nuvem** dele, e clique em **Adicionar cópia**.

| Configuração | Opções | Padrão |
| --- | --- | --- |
| **De** | uma pasta no dispositivo (`D:\Exports`, `/srv/exports`, `\\nas01\exports`), ou uma unidade compartilhada salva e uma pasta dentro dela | — |
| **Para** | um local de armazenamento, ou o [armazenamento compartilhado](/docs/remote-access/shared-storage/#copies-and-cloud-drives-on-devices), e uma pasta dentro dele | `<nome do dispositivo>/<última parte da pasta>/` (no armazenamento compartilhado `devices/<nome do dispositivo>/<última parte da pasta>/`), ou uma livre ([abaixo](#one-folder-one-writer)) |
| **Direção** | **Enviar** (dispositivo → bucket), **Baixar** (bucket → dispositivo), **Nos dois sentidos** | Enviar |
| **Exclusões** (um sentido) | **Manter**: um arquivo excluído na origem continua no outro lado. **Espelhar**: ele é excluído lá também, se esta cópia o copiou | Manter |
| **Quando os dois lados alteraram um arquivo** (nos dois sentidos) | **Manter os dois**, **O mais recente vence**, **O dispositivo vence**, **O bucket vence** | Manter os dois |
| **Verificar a cada** | de 1 minuto a 24 horas | 5 minutos |
| **Somente em um horário diário** | de e até, no horário local do dispositivo, como das 20:00 às 06:00 | sempre |
| **Limite de velocidade** | Mbit/s | sem limite |
| **Ignorar arquivos com o nome** | um padrão por linha; `*` representa quaisquer caracteres | `~$*`, `*.tmp`, `Thumbs.db`, `desktop.ini`, `.DS_Store` |
| **Parar e perguntar se uma execução excluir mais de** | uma porcentagem dos arquivos | 25 % |

Cada cópia mostra o estado, a última execução, os arquivos e bytes sincronizados, quantos conflitos ela salvou e os
erros da última execução (até 20 caminhos). O menu dela tem **Executar agora**, **Pausar** e **Retomar**, **Editar** e
**Excluir**.

**Excluir** para a cópia. Não exclui nada, nem no bucket nem no dispositivo. O dispositivo guarda o índice da cópia por
7 dias, caso ela volte.

### Uma pasta, um gravador {#one-folder-one-writer}

Em um local de armazenamento, duas cópias ou unidades na nuvem não podem usar a mesma pasta, nem uma dentro da outra
(`a/` e `a/b/`; o topo do local contém todas as pastas), quando pelo menos uma delas grava no bucket: uma cópia de
envio ou nos dois sentidos, ou uma unidade na nuvem que não é somente leitura. Elas sobrescreveriam e excluiriam os
arquivos uma da outra. Isso vale para todos os dispositivos da organização. Cópias de download e unidades somente
leitura podem compartilhar uma pasta.

Adicionar ou editar uma cópia ou unidade assim é recusado, com uma mensagem que lista as cópias e unidades no caminho.
Escolha outra pasta. A pasta padrão de uma cópia nova evita uma pasta ocupada: se `web-01/Exports/` estiver ocupada, ela
passa a ser `web-01/Exports 2/`, depois `web-01/Exports 3/`. Ela não consegue evitar uma unidade na nuvem que grava no
local inteiro, ou na pasta do dispositivo (`web-01/`): dê a essa unidade uma pasta própria, ou acesso somente leitura.

### Direção e exclusões {#direction-and-deletions}

* **Enviar**: o bucket fica com o que o dispositivo tem. Um arquivo alterado no bucket é substituído pela versão do
  dispositivo na próxima vez que o Procy comparar o bucket inteiro (veja [cópias grandes](#large-copies)). Arquivos que
  só estão no bucket continuam lá, a menos que tenham sido copiados do dispositivo e depois excluídos nele, com
  **Espelhar**.
* **Baixar**: o dispositivo fica com o que o bucket tem. O mesmo, no outro sentido.
* **Nos dois sentidos**: alterações em qualquer lado vão para o outro, inclusive exclusões. É uma sincronização de fato
  nos dois sentidos, por isso não tem a configuração Exclusões.

**Espelhar** exclui no destino só os arquivos que esta cópia copiou e que depois foram excluídos na origem. Arquivos
que ela nunca copiou, como os que já estavam antes na pasta do bucket ou que outra pessoa colocou lá, nunca são
excluídos. Da mesma forma, uma cópia nos dois sentidos nunca exclui um arquivo do qual não tem registro: um arquivo
encontrado em um só lado é copiado para o outro.

### Nos dois sentidos: as regras {#both-ways-the-rules}

O Procy guarda, para cada arquivo, o estado em que os dois lados concordaram pela última vez. Uma execução compara cada
lado com ele:

| Dispositivo | Bucket | O que acontece |
| --- | --- | --- |
| alterado | inalterado | enviado |
| inalterado | alterado | baixado |
| alterado | alterado, com o mesmo conteúdo | nada é transferido |
| alterado | alterado | **Quando os dois lados alteraram um arquivo** decide |
| novo | novo, diferente | **Quando os dois lados alteraram um arquivo** decide |
| excluído | inalterado | excluído no bucket |
| inalterado | excluído | excluído no dispositivo |
| excluído | alterado | baixado: uma alteração vence uma exclusão |
| alterado | excluído | enviado |

Quando os dois lados alteraram um arquivo:

| Opção | O que acontece |
| --- | --- |
| **Manter os dois** | o arquivo do dispositivo mantém o nome nos dois lados; a versão do bucket é salva ao lado dele (abaixo) |
| **O mais recente vence** | a versão modificada por último é mantida nos dois lados; a do dispositivo, quando os horários são iguais |
| **O dispositivo vence** | a versão do dispositivo é mantida nos dois lados |
| **O bucket vence** | a versão do bucket é mantida nos dois lados |

Com **Manter os dois**, a versão do bucket é salva nos dois lados como `name (conflict, bucket, 2026-12-25 14.03).ext`.
O horário é o horário local do dispositivo; `, 2`, `, 3` e assim por diante são acrescentados quando o nome já existe.

**O mais recente vence** compara os horários de modificação dos arquivos, então um dispositivo com o relógio errado
escolhe o vencedor errado.

Só **Manter os dois** mantém as duas versões. Com as outras opções, a versão que perde se vai, a menos que o bucket
guarde versões excluídas ou antigas (veja o [passo 2](#2-keep-deleted-files-for-a-while)), ou o dispositivo tenha um
backup.

### Retido: uma execução que excluiria muita coisa {#held-a-run-that-would-delete-a-lot}

Uma execução para antes de alterar qualquer coisa, e a cópia mostra **Retido**, quando:

| Motivo | O que o Procy viu |
| --- | --- |
| A pasta de origem não existe | a pasta não está lá, mas arquivos já foram copiados antes. Um disco ou uma unidade compartilhada pode estar desconectado |
| A pasta de origem está vazia | ela está lá e vazia, e a execução excluiria arquivos no outro lado |
| A pasta do bucket está vazia | ela está vazia, e a execução excluiria arquivos no dispositivo |
| Um índice novo | o índice da cópia é novo ou foi refeito (veja [cópias grandes](#large-copies)), e a execução excluiria arquivos |
| Exclusões demais | a execução excluiria mais do que a porcentagem definida dos arquivos da cópia |
| O armazenamento do Procy está cheio | a cópia envia para o [armazenamento compartilhado no armazenamento do Procy](/docs/remote-access/shared-storage/#the-size-limit-procy-storage), que passou do limite de tamanho. Ela recomeça sozinha assim que houver espaço; não há **Continuar** |

Uma pasta de origem ou do bucket vazia retém uma execução que excluiria arquivos, independentemente do que o índice
registre. A primeira execução depois de um índice novo ou refeito nunca exclui nada sem **Continuar**. Uma execução que
exclui 10 arquivos ou menos nunca é retida pela porcentagem. Uma porcentagem de 0 ou 100 desativa essa verificação; as
outras continuam retendo.

Veja o que aconteceu. Se as exclusões estiverem certas, clique em **Continuar**: a execução prossegue, desta vez.
**Cancelar e pausar** pausa a cópia e não exclui nada. No caso de exclusões demais, aumentar a porcentagem em
**Editar** também deixa a próxima execução prosseguir.

### O horário diário {#the-daily-window}

Uma execução só começa dentro do horário. Os arquivos que estão sendo copiados quando o horário termina são concluídos;
o resto espera o próximo horário. **Executar agora** fora do horário também espera por ele. Sem um horário, a cópia é
executada a qualquer momento.

### Cópias grandes {#large-copies}

As cópias são feitas para pastas com muitos arquivos e para primeiras cópias de terabytes.

* **Nada é copiado duas vezes.** Um arquivo com o mesmo tamanho e conteúdo (CRC32C) nos dois lados nunca é
  transferido. Então, se o bucket já tiver os arquivos, por exemplo de um `gcloud storage rsync`, a primeira execução
  só os compara.
* **Envios interrompidos continuam.** Arquivos acima de 8 MiB são enviados em partes. Depois de uma reinicialização do
  dispositivo ou do cliente, ou de uma conexão perdida, o envio continua de onde parou, por até seis dias.
* **Arquivos inalterados não são lidos de novo.** O dispositivo guarda um índice do que copiou. Um arquivo cujo
  tamanho e horário de modificação não mudaram não é lido.
* **O bucket não é listado a cada execução.** Uma cópia de envio lista o bucket na primeira execução, depois uma vez
  por dia, após uma execução que não terminou corretamente e quando o bucket recusou uma gravação porque algo mudou
  lá. Nesse meio-tempo, ela confia no índice, então uma execução sobre um milhão de arquivos inalterados não faz
  nenhuma solicitação ao Google. As cópias de download e nos dois sentidos listam o bucket a cada execução.
* **Arquivos sendo gravados esperam.** Um arquivo alterado nos últimos 10 segundos fica para a próxima execução.
* **Vários arquivos ao mesmo tempo.** 8 por padrão; a configuração `max_parallel` do dispositivo muda isso.
* **Conteúdo verificado.** Todo envio leva o CRC32C dele, então o Google recusa um arquivo que mudou no caminho. Os
  downloads são gravados em um arquivo temporário `.procy-….tmp` ao lado do arquivo, verificados e depois renomeados
  para o lugar. Nada no bucket que tenha mudado nesse meio-tempo é sobrescrito: o Procy olha de novo na próxima
  execução.

O índice fica na pasta de dados do dispositivo, `storage/copies/<copy id>`. Se ele for excluído, a próxima execução
compara os dois lados por completo. Arquivos que já são iguais não são copiados de novo, e essa execução não exclui
nada sem **Continuar**.

O uso de memória não cresce com o número de arquivos. Um dispositivo de 32 bits pode copiar até cerca de 10 milhões de
arquivos em uma cópia.

### O que não é copiado {#what-isnt-copied}

* **Links e arquivos especiais** (links simbólicos, junções do Windows, dispositivos e marcadores de posição de nuvem
  que não podem ser lidos) são deixados de lado. Eles nunca são excluídos em nenhum dos lados.
* **Nomes que o outro lado não comporta**, como `a:b.txt` no Windows, são ignorados. Eles aparecem nos erros da cópia,
  nunca são renomeados.
* **Links físicos e permissões.** Um arquivo com dois links físicos é copiado duas vezes. Os arquivos no bucket não têm
  dono nem permissões; os arquivos que o dispositivo baixa recebem os padrões da pasta.
* **O horário de modificação é mantido**, no `goog-reserved-file-mtime` do objeto, como faz o `gcloud storage`.
* **Pastas vazias** viram objetos `folder/` no bucket, como o console do Google Cloud as cria.
* **Arquivos ignorados** e os arquivos temporários `.procy-*.tmp`.

### Uma unidade compartilhada como origem {#a-shared-drive-as-the-source}

Uma cópia pode ler uma unidade compartilhada que esteja [salva na aba Unidades do dispositivo](/docs/remote-access/drives/#save-a-shared-drive).
O dispositivo então recebe a senha da unidade compartilhada para lê-la. Ela é selada de modo que só este dispositivo
possa abri-la, fica apenas na memória do dispositivo e é descartada quando a cópia é excluída. O dispositivo lê o
compartilhamento como a unidade faz: assinado, criptografado quando o servidor de arquivos oferece isso, nunca como
convidado.

Se você não quer que o dispositivo receba a senha, faça o sistema operacional do dispositivo conectar o
compartilhamento e copie-o como pasta: `\\nas01\exports`, ou `/mnt/exports` no Linux. O cliente Procy precisa conseguir
lê-lo com a conta com que é executado. No Windows essa conta é Local System, que acessa um compartilhamento com a conta
do próprio computador em um domínio.

## Unidades na nuvem {#cloud-drives}

{{< hint type=note >}}
As unidades na nuvem funcionam em dispositivos Linux (amd64 e arm64) e Windows. Elas precisam do programa `procy` ao
lado do cliente Procy, que os instaladores colocam ali. Veja [o lado do dispositivo](/docs/devices/cloud-storage/#cloud-drives).
{{< /hint >}}

Abra o dispositivo, a aba **Arquivos → Armazenamento em nuvem** dele, e clique em **Adicionar unidade na nuvem**.

| Configuração | Opções | Padrão |
| --- | --- | --- |
| **Local de armazenamento** | um local de armazenamento, ou o armazenamento compartilhado, e uma pasta dentro dele | — |
| **Como letra de unidade** ou **Em uma pasta vazia** | Windows: uma letra de unidade (`Z:`) ou uma pasta vazia; Linux: uma pasta vazia (`/mnt/archive`) | Windows: uma letra livre (abaixo) |
| **Somente leitura** | sim ou não | não |
| **Cache local**, **No máximo** | quanto do disco do dispositivo o cache pode usar, em GiB (1.024 MiB) | 10 GiB |
| **Deixar livre no disco** | o cache deixa livre no disco pelo menos essa quantidade | 1 GiB |
| **Manter arquivos não usados por** | arquivos que ninguém abriu por esse tempo saem do cache | 7 dias |
| **Enviar após** | segundos que um arquivo precisa ficar fechado e sem alterações antes de ser enviado | 5 segundos |
| **Atualizar listas de pastas após** | por quanto tempo uma lista de pasta é considerada válida; alterações que outras pessoas fazem no bucket aparecem depois desse tempo | 60 segundos |
| **Para todos os usuários do dispositivo** | ativado: todas as contas do dispositivo veem a unidade; desativado: só a conta do cliente Procy | ativado |

Uma pasta é criada se não existir. No Windows, sem uma escolha, a unidade recebe a primeira letra, de `Z:` para baixo,
que nenhuma outra unidade na nuvem do dispositivo tenha. O Procy não consegue ver quais letras estão ocupadas no
dispositivo: escolha uma que não esteja.

Cada unidade mostra se está montada (ou por que não), o cache que usa, os arquivos que aguardam envio, os conflitos que
salvou e os últimos erros.

### Como ela se comporta {#how-it-behaves}

* **Leitura.** Os arquivos são lidos em partes, conforme os programas pedem, e guardados no cache. Abrir um arquivo de
  10 GB para ler a primeira página lê só essa página.
* **Salvamento.** Um arquivo é salvo primeiro no cache e enviado depois de ficar fechado e sem alterações durante
  **Enviar após**. Os programas nunca esperam pela rede.
* **Reinicializações e interrupções.** Os arquivos ainda não enviados ficam no cache, também quando o dispositivo ou o
  cliente reinicia, e são enviados quando o bucket puder ser acessado de novo. Os arquivos que estão no cache ainda
  podem ser lidos enquanto o bucket não pode ser acessado.
* **Alterado por outra pessoa.** Se um arquivo foi alterado no bucket depois que um programa no dispositivo o leu, o
  salvamento não o substitui: ele vai para uma cópia ao lado com "conflict" no nome.
* **Pastas.** Uma pasta é um nome com que os arquivos dentro dela começam, ou um objeto `folder/`. Assim, buckets
  gravados por outros programas aparecem corretamente. Renomear um arquivo o copia e exclui o antigo. Renomear uma
  pasta renomeia cada arquivo dentro dela, um depois do outro: por um momento, outras pessoas veem alguns arquivos com
  cada nome.
* **Espaço.** A unidade mostra o espaço livre do disco do cache. O bucket não tem tamanho.
* **Quem a vê.** No Windows, a unidade pertence ao serviço do cliente Procy e todas as contas a veem, como uma unidade
  de rede. No Linux, **Para todos os usuários** requer `user_allow_other` em `/etc/fuse.conf`, ou o cliente rodando
  como root. Sem isso, só a conta do cliente vê a unidade, e o status dela diz isso. Os arquivos aparecem como sendo da
  conta do cliente.

**Excluir** espera até que todos os arquivos pendentes tenham sido enviados, por até 10 minutos, e depois remove a
unidade. Nada é excluído no bucket. Os arquivos que não puderam ser enviados até lá ficam na pasta de cache do
dispositivo.

### Não serve para tudo {#not-for-everything}

Não guarde isto em uma unidade na nuvem:

* bancos de dados, discos de máquinas virtuais e arquivos de dados do Outlook (`.pst`);
* arquivos que vários programas ou computadores gravam ao mesmo tempo. Duas unidades na nuvem no mesmo bucket não
  bloqueiam arquivos uma para a outra.

Copie esses arquivos com o backup do próprio programa.

## A página Túneis {#the-tunnels-page}

A página **Túneis** também mostra unidades e armazenamento em nuvem:

* No **mapa**, cada dispositivo mostra as unidades mapeadas, unidades na nuvem e cópias dele. Cada local de
  armazenamento é uma nuvem à direita, com uma linha até cada dispositivo que o usa. A linha se move enquanto arquivos
  são copiados ou enviados, e fica vermelha e tracejada quando algo precisa de atenção. Clique em um dispositivo para
  ver as unidades e cópias dele, com botões para **Mapear unidade** e para abrir **Armazenamento em nuvem**.
* Na **lista**, escolha **Unidades** para listar as unidades mapeadas (quem as mapeou, de qual computador), as unidades
  na nuvem e as cópias, por dispositivo. Cada item leva à aba dele. O [armazenamento compartilhado](/docs/remote-access/shared-storage/#open-drives)
  que as pessoas têm aberto nos computadores delas também aparece na lista.

## Estados e solução de problemas {#states-and-troubleshooting}

### Estados de uma cópia {#states-of-a-copy}

| Estado | Significado |
| --- | --- |
| **Aguardando o dispositivo** | o dispositivo ainda não informou a cópia. Ele recebe as configurações quando estiver online |
| **Aguardando** | até a próxima execução, ou até o horário começar |
| **Verificando** | comparando o dispositivo com o bucket |
| **Copiando** | arquivos estão sendo transferidos; mostra quantos e quanto falta |
| **Atualizado** | a última execução terminou |
| **Retido** | veja [retido](#held-a-run-that-would-delete-a-lot) |
| **Pausada** | alguém a pausou |
| **Erro** | a execução falhou; a mensagem diz por quê |
| **Recusado** | o dispositivo não a aceitou; veja abaixo |

### Estados de uma unidade na nuvem {#states-of-a-cloud-drive}

| Estado | Significado |
| --- | --- |
| **Montada** | em uso; diz quantos arquivos aguardam envio |
| **Montando** | iniciando |
| **Não montada** | a mensagem diz por quê |
| **Parando** | enviando o que está pendente antes de ser removida |

Quando o dispositivo está offline, as duas mostram o último relatório dele, com o horário.

### Problemas comuns {#common-problems}

| Mensagem ou sintoma | O que fazer |
| --- | --- |
| "Atualize o cliente do Procy em NAME para a versão 0.44.0 ou mais recente para usar o armazenamento em nuvem." | [Atualize o cliente](/docs/devices/client-pairing/#updating-clients). Clientes mais antigos continuam funcionando; só não têm armazenamento em nuvem |
| Recusado: "Não permitido pela configuração deste dispositivo" | não está em `allowed_paths` nem em `allowed_buckets`, é uma pasta protegida, ou o recebimento de arquivos está desativado. Veja [o lado do dispositivo](/docs/devices/cloud-storage/#what-the-device-refuses) |
| Ao salvar, aparece que outra cópia ou unidade na nuvem usa a mesma pasta | outra cópia ou unidade do local usa a mesma pasta, ou uma dentro dela ou em volta dela, e uma delas grava. Veja [uma pasta, um gravador](#one-folder-one-writer) |
| A cópia de uma unidade compartilhada parou: senha errada | ela espera até que a senha salva mude, a cópia seja editada ou alguém clique em **Executar agora** |
| "NAME está com o armazenamento em nuvem desativado na configuração" | `[storage] enabled = false` no `rport.conf` dele, ou um erro nessa seção |
| Recusado: sem suporte (unsupported) | uma unidade na nuvem em um dispositivo que não pode executá-la: não é Linux nem Windows, ou não há um `procy` utilizável ao lado do cliente |
| Recusado pelo servidor | o local ou a unidade compartilhada salva não existe mais, o cofre está bloqueado, ou a chave não consegue gerar um token. A mensagem diz qual |
| "O bucket ainda não tem o rótulo da sua organização" | com a conta Google do Procy: execute o comando do rótulo que o site mostra e salve de novo |
| Ao salvar, aparece que o local de armazenamento é só de adição | só backups, cópias de envio com **Manter**, cópias de download e unidades somente leitura podem usá-lo. Veja [locais só de adição](#add-only-locations) |
| 403 ou "permission denied" do Google | a conta não tem o papel no bucket. **Verificar acesso** mostra o que funciona |
| Não pode gravar arquivos | só cópias de download e unidades somente leitura funcionam. Dê `roles/storage.objectUser`, não `objectViewer` |
| Retido: a pasta não existe ou está vazia | reconecte o disco ou o compartilhamento. Use **Continuar** só se ela estiver realmente vazia agora |
| Alguns arquivos aparecem como erros | nomes que o outro lado não comporta, ou arquivos que estavam bloqueados. Os outros arquivos continuam sendo copiados |
| Só a conta do cliente vê a unidade (Linux) | adicione `user_allow_other` a `/etc/fuse.conf` |

O log do dispositivo tem os detalhes: veja [logs](/docs/devices/cloud-storage/#logs).

## Custos {#costs}

O Google cobra o bucket de você: armazenamento, operações (cada listagem, leitura e gravação é uma solicitação) e
dados que saem da rede do Google ou atravessam regiões. Enviar dados para o Google não tem custo de transferência;
baixar para um dispositivo tem. A exclusão reversível e as versões antigas são cobradas como dados armazenados enquanto
são mantidas. Veja os [preços do Google](https://cloud.google.com/storage/pricing).

O Procy não transporta nenhum dos dados, então o armazenamento em nuvem não custa nada do lado do Procy e não conta
para a sua [transferência](/docs/hosted/billing-and-usage/).

As cópias mantêm baixo o número de solicitações ao Google: uma cópia de envio lista o bucket uma vez por dia, não a
cada execução, e arquivos inalterados não geram solicitações. Uma cópia de download ou nos dois sentidos lista a pasta
dela no bucket a cada execução, uma solicitação a cada 1.000 arquivos, então escolha um **Verificar a cada** maior para
cópias grandes nos dois sentidos.

## Segurança e privacidade {#security-and-privacy}

* **O conteúdo dos arquivos vai diretamente entre o seu dispositivo e o seu bucket do Google Cloud Storage; os
  servidores do Procy nunca o recebem.** Ele é criptografado com HTTPS no caminho.
* **A chave da conta de serviço** fica criptografada no cofre da organização e nunca mais é exibida. Ela nunca vai
  para um dispositivo. O servidor a usa para criar tokens que duram uma hora e que o Google limita ao bucket e à pasta
  do local: somente leitura para cópias de download e unidades somente leitura.
* **A conta Google do Procy** não precisa de chave. Ela só usa buckets que têm o rótulo da sua organização, e o servidor
  limita os tokens dela ao bucket e à pasta do local, como com uma chave.
* **Os locais só de adição** dão aos dispositivos tokens que podem adicionar e ler arquivos, nunca alterar nem excluir um
  arquivo, e apenas na pasta do próprio item.
* **O local de armazenamento é a fronteira de segurança.** Um dispositivo com qualquer cópia ou unidade na nuvem em um
  local pode ler e gravar tudo o que está na pasta do local, não só a pasta da própria cópia ou unidade (somente
  leitura, se tudo o que ele tem ali são cópias de download e unidades somente leitura). Use um local por local físico
  ou pasta para manter os locais físicos separados.
* **O acesso do próprio dispositivo** empresta a identidade do Google do dispositivo aos administradores da
  organização, para qualquer bucket que a conta do dispositivo alcance. Limite isso com `allowed_buckets` no
  dispositivo.
* **Segredos para um único dispositivo.** Tokens e senhas de compartilhamentos são selados com uma chave que só o
  dispositivo tem (`storage.key` na pasta de dados dele). Os servidores do Procy que os repassam não conseguem abri-los.
  O dispositivo os mantém só na memória.
* **O dispositivo também decide.** `[storage] enabled = false` no `rport.conf` dele desativa o armazenamento em nuvem
  (que fica desativado por padrão quando os comandos remotos estão desativados), e `allowed_paths` e `allowed_buckets`
  limitam o que o site pode configurar. As pastas do sistema e as próprias pastas do cliente sempre ficam protegidas
  contra gravação. Veja [o lado do dispositivo](/docs/devices/cloud-storage/).
* **Quem pode.** Todos que podem ver um dispositivo veem as cópias e unidades na nuvem dele. Só administradores as
  adicionam, alteram, executam e excluem. Só administradores com a permissão `vault` gerenciam locais de
  armazenamento. Veja [permissões](/docs/hosted/permissions-model/#cloud-storage).
* **O log de auditoria** tem toda alteração em locais, cópias e unidades, e todo **Executar agora**, **Pausar**,
  **Retomar** e **Continuar**. Ele nunca tem uma chave, um token ou uma senha.

Assim como com comandos e scripts, um administrador já pode executar qualquer coisa em um dispositivo. O armazenamento
em nuvem não muda isso. Desative-o nos dispositivos que nunca podem copiar arquivos para fora.

## Pela API {#through-the-api}

A API tem tudo o que o site tem. Veja a [referência da API](/docs/api/) (*Cloud Storage*):

| Endpoint | O que faz |
| --- | --- |
| `GET`, `POST /storage/locations`; `GET`, `PUT`, `DELETE /storage/locations/{id}` | locais de armazenamento |
| `POST /storage/locations/{id}/check` | verificar o acesso de um local |
| `/backups` | [backups](/docs/devices/backups/#through-the-api) |
| `GET /storage` | todas as cópias e unidades na nuvem que você pode ver, com o status |
| `GET /clients/{id}/storage` | as cópias e unidades na nuvem de um dispositivo, e se ele tem suporte a elas |
| `GET`, `POST /clients/{id}/storage/copies`; `GET`, `PUT`, `DELETE …/copies/{copy_id}` | cópias |
| `POST …/copies/{copy_id}/run`, `/pause`, `/resume`, `/continue` | Executar agora, Pausar, Retomar, Continuar |
| `GET`, `POST /clients/{id}/storage/drives`; `GET`, `PUT`, `DELETE …/drives/{drive_id}` | unidades na nuvem |

Uma cópia ou unidade na nuvem no [armazenamento compartilhado](/docs/remote-access/shared-storage/#through-the-api) tem o
id de local `shared`. `GET /storage/locations` não o lista.

```shell
curl -s -u 'you@example.com:<api-token>' -X POST \
  https://procy.sh/api/v1/clients/<client-id>/storage/copies/<copy-id>/run
```

## Pela linha de comando {#from-the-command-line}

[`procy`](/docs/api-and-cli/cli/#procy-storage) 1.15.0 ou mais recente:

```shell
procy storage locations          # the storage locations, and how devices reach them
procy storage list               # every copy and cloud drive, with its state
procy storage list file-server   # those of one device
procy storage run COPY           # start a copy now
procy storage pause COPY
procy storage resume COPY
procy storage continue COPY      # let a held copy go on
```

## Servidores auto-hospedados {#self-hosted-servers}

O armazenamento em nuvem vem ativado por padrão. O servidor precisa de HTTPS de saída para o Google nos locais com
chave. Veja [armazenamento em nuvem](/docs/self-hosting/fine-tuning-the-server/#cloud-storage) nas configurações do
servidor.

Se você desativar o armazenamento em nuvem no servidor, ou voltar para um servidor anterior à 0.44, os dispositivos da
0.44 que se conectarem a ele param todas as cópias e unidades na nuvem, também as que usam o acesso do próprio
dispositivo. Nada é excluído: os índices das cópias e os caches das unidades ficam nos dispositivos, para quando ele
for ativado de novo.
