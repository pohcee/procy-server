---
title: "Backups"
weight: 28
slug: backups
source_hash: b6bbd8e75295c19c91f6e26fe42422209d664dcb503723a1f6e1e8e314cda001
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Os backups requerem a versão 0.50.0 ou mais recente do cliente Procy no dispositivo e, se você mesmo hospeda o
servidor Procy, também do servidor.
{{< /hint >}}

Muitos dispositivos já fazem backups: um programa no dispositivo grava um backup em uma pasta toda noite, por exemplo. Os
**Backups** do Procy copiam o mais recente desses backups para um bucket do seu próprio Google Cloud Storage, em um
agendamento. Por padrão, eles mantêm um backup por semana, excluem os mais antigos e enviam um e-mail aos administradores
quando os backups param de chegar.

O Procy copia backups. Ele não os cria: o dispositivo, ou um programa nele, ainda precisa gravá-los na pasta.

Os backups usam o [armazenamento em nuvem](/docs/remote-access/cloud-storage/). O conteúdo dos arquivos vai diretamente
do dispositivo para o Google; os servidores do Procy nunca o recebem. O Google cobra o bucket de você.

## Cópias e backups {#copies-and-backups}

| | Cópia | Backup |
| --- | --- | --- |
| O que copia | uma pasta inteira, mantida em sincronia com o bucket | só o backup mais recente de uma pasta, depois que ele termina |
| Quando | a cada poucos minutos, ou dentro de um horário diário | quando um [agendamento](#when-it-runs) manda, ou em **Executar agora** |
| O que o dispositivo pode fazer no bucket | adicionar, alterar e excluir arquivos, a menos que o local seja só de adição | só adicionar e ler arquivos |
| Arquivos antigos | mantidos, ou excluídos com **Espelhar** | o Procy mantém um por semana, ou os últimos, e exclui o resto |
| Alertas | nenhum | um e-mail quando nenhum backup chegou a tempo |

## Nomes {#names}

| Nome | O que é |
| --- | --- |
| **Backup** | a configuração: qual dispositivo e pasta, qual local de armazenamento, o que manter e quando é executado |
| **Um backup que o dispositivo fez** | uma pasta ou um arquivo na pasta do dispositivo, como `nightly_2026-12-28`. O Procy o copia inteiro |
| **Local de armazenamento só de adição** | um [local de armazenamento](/docs/remote-access/cloud-storage/#names) em que os dispositivos podem adicionar e ler arquivos, mas nunca alterar nem excluir um arquivo |

## Configurar {#set-it-up}

Você precisa de um projeto do Google Cloud com faturamento e do comando
[`gcloud`](https://cloud.google.com/sdk/docs/install). Os exemplos usam o projeto `example-project` e o bucket
`example-backups`.

### 1. Criar o bucket {#1-create-the-bucket}

```shell
gcloud storage buckets create gs://example-backups --project=example-project \
  --location=europe-west1 --uniform-bucket-level-access --public-access-prevention
```

Use um bucket só para os backups. Escolha um local perto dos seus dispositivos.

### 2. Guardar os arquivos excluídos por 7 dias {#2-keep-deleted-files-for-7-days}

Ative a **exclusão reversível** (soft delete) por 7 dias, para que um backup que o Procy excluiu ainda possa ser
recuperado durante uma semana:

```shell
gcloud storage buckets update gs://example-backups --soft-delete-duration=7d
```

O Google a ativa nos buckets novos, por 7 dias, a menos que a sua organização tenha mudado isso. **Verificar acesso**, no
site, mostra por quanto tempo os arquivos excluídos podem ser recuperados. Os arquivos em exclusão reversível são cobrados
como dados armazenados enquanto são mantidos.

### 3. Dar acesso ao Procy {#3-give-procy-access}

Um administrador com a permissão `vault` adiciona o local de armazenamento em **Configurações → Armazenamento em nuvem →
Adicionar local**. Os backups precisam de um local em que **Os dispositivos só podem adicionar arquivos** esteja ativado.
Em **Acesso**, escolha uma destas opções:

* **A conta Google do Procy**: nenhuma chave para guardar. Você dá à própria conta Google do Procy acesso ao seu bucket
  (veja [acesso sem chave](#access-without-a-key)). O site só mostra esta opção quando o servidor a oferece.
* **Chave de conta de serviço**: como nas cópias, veja [dar acesso](/docs/remote-access/cloud-storage/#3-give-access). A
  conta da chave precisa de `roles/storage.objectUser` no bucket. O Procy exclui os backups antigos com ela.

**O acesso do próprio dispositivo** não pode ser usado para backups, porque o Procy não consegue limitar o que o
dispositivo faz com ele.

Depois marque **Os dispositivos só podem adicionar arquivos** e salve. O Procy verifica o acesso e mostra o que funcionou
(veja [locais só de adição](#add-only-locations)).

### 4. Adicionar o backup {#4-add-the-backup}

Abra **Backups** no menu e clique em **Adicionar backup**. Você também pode clicar em **Adicionar backup** na aba
**Arquivos → Armazenamento em nuvem** de um dispositivo.

| Configuração | O que é | Padrão |
| --- | --- | --- |
| **Nome** | como "Backups noturnos" | nenhum |
| **Dispositivo** | o dispositivo que faz os backups. Não pode ser alterado depois | nenhum |
| **Pasta** | onde o dispositivo salva os backups, como `D:\Backups` ou `/srv/backups` | nenhum |
| **Quais itens são backups** | um padrão; veja [quais itens são backups](#which-entries-are-backups) | `*` |
| **Local de armazenamento** | um local só de adição | nenhum |
| **Pasta no local** | para onde os backups vão no bucket | `<nome do dispositivo>/<nome do backup>/` |
| **O que manter** | **Um por semana, das últimas** tantas **semanas**, e **Além dos últimos** tantos **backups** | um por semana, das últimas 4 semanas |
| **Quando é executado** | **Nestes dias**, **Todos os dias**, **Cron** ou **Só “Executar agora”**, com **Às** e **Fuso horário** | domingos, 03:00, seu fuso |
| **Enviar e-mail aos administradores quando nenhum backup chegar em** | horas; 0 desativa os alertas | 192 horas |
| **Concluído após ficar sem mudanças por** (em **Avançado**) | veja [quando um backup está concluído](#when-a-backup-is-finished) | 10 minutos |
| **Limite de velocidade** (em **Avançado**) | Mbit/s | sem limite |
| **Ignorar arquivos com o nome** (em **Avançado**) | um padrão por linha; `*` representa quaisquer caracteres | nenhum |

O formulário salva o backup e, a menos que você tenha escolhido **Só “Executar agora”**, um
[agendamento](/docs/automation/schedules/) do tipo **Backup** que o executa.

### 5. A primeira execução {#5-the-first-run}

Clique em **Executar agora** no menu do backup, ou espere o agendamento. A página do backup mostra a execução:
**Aguardando início**, **Em execução**, **Verificando o bucket** e depois **Copiado**. Em **Backups copiados** você vê o
backup que chegou, com o tamanho e como ele é mantido.

## Acesso sem chave {#access-without-a-key}

Com **A conta Google do Procy**, o Procy não guarda nenhuma chave sua. O site mostra o e-mail da conta e os comandos a
executar, com o seu bucket e a sua organização já preenchidos. Execute-os no Google Cloud Shell, ou onde o `gcloud`
estiver conectado ao seu projeto:

```shell
# 1. Access to its files and labels
gcloud storage buckets add-iam-policy-binding gs://example-backups \
  --member=serviceAccount:<Procy's account> --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-backups \
  --member=serviceAccount:<Procy's account> --role=roles/storage.legacyBucketReader

# 2. The label of your organization
gcloud storage buckets update gs://example-backups --update-labels=procy-organization=<organization id>
```

* **Storage Object Admin** permite ao Procy listar os arquivos, dar aos dispositivos acesso para adicionar arquivos e
  excluir backups antigos.
* **Storage Legacy Bucket Reader** permite ao Procy ler os rótulos do bucket e a configuração de exclusão reversível.
* **O rótulo** `procy-organization=<organization id>` diz que o bucket pertence à sua organização. A conta do Procy é a
  mesma para todas as organizações. Sem o rótulo, qualquer pessoa que saiba o nome do seu bucket poderia tentar usá-lo
  pelo Procy. O Procy lê o rótulo antes de adicionar o local, e de novo antes de dar um novo acesso a um dispositivo. Se
  o rótulo não existir ou indicar outra organização, o Procy não usa o bucket.

Dê os papéis no bucket, não no projeto, para que a conta do Procy alcance só este bucket. Para retirar o acesso do Procy,
remova as duas atribuições de papel.

## Locais só de adição {#add-only-locations}

Em um local com **Os dispositivos só podem adicionar arquivos**, os dispositivos recebem um acesso que pode adicionar
arquivos e lê-los, mas nunca alterar nem excluir um arquivo. Assim, um dispositivo invadido, ou um programa nele que dá
errado, não pode excluir nem sobrescrever os backups que já estão no bucket.

Os backups antigos são excluídos pelo servidor do Procy, com o acesso do próprio local, nunca por um dispositivo. O acesso
do servidor nunca é enviado a um dispositivo.

Cada backup, cópia ou unidade na nuvem em um local só de adição tem acesso apenas à própria pasta. Assim, vários
dispositivos podem compartilhar um local, e nenhum pode ler os backups de outro dispositivo nem adicionar nada a eles.
Um item com a pasta vazia (o topo do local) ainda alcança o local inteiro: dê a cada um uma pasta própria.

Um local só de adição precisa de uma pasta própria no bucket. Outro local de armazenamento da organização no mesmo
bucket não pode ter a mesma pasta, uma pasta dentro dela nem uma em volta dela, seja só de adição ou não. O
armazenamento compartilhado não pode ficar em um local só de adição.

**Verificar acesso** em um local só de adição verifica, além da leitura e da gravação:

* **Os dispositivos não podem excluir arquivos, como deve ser**: o Procy tentou excluir o arquivo de teste com o acesso
  de um dispositivo, e o Google recusou. Esse é o resultado bom.
* **O Procy pode excluir backups antigos**: o acesso do próprio local pode excluir. Se não puder, os backups antigos
  ficam no bucket.
* **O bucket tem o rótulo desta organização** (só com a conta Google do Procy).

Além dos backups, um local só de adição só aceita cópias de envio com **Manter**, cópias de download e unidades na nuvem
somente leitura.

## Quais itens são backups {#which-entries-are-backups}

**Quais itens são backups** é um padrão para os itens da **Pasta**. Cada pasta ou arquivo que corresponde é um backup.
Cada execução copia só o mais recente, depois que ele termina. Os mais antigos nunca são copiados.

* `*` pega todos os itens da pasta. Isso serve para um programa que grava cada backup como um arquivo ou uma pasta
  própria, como `D:\Backups\2026-12-28.zip`.
* `*/nightly_*` pega os itens cujo nome começa com `nightly_`, uma pasta abaixo. Com a pasta `/srv/backups`, isso é
  `/srv/backups/web/nightly_2026-12-28` e `/srv/backups/mail/nightly_2026-12-28`, mas não
  `/srv/backups/web/weekly_2026-12-27`.

Um padrão tem até 4 partes, separadas por `/`. Em cada parte, `*` representa quaisquer caracteres e `?` um caractere.
Links nunca são incluídos, e os arquivos em **Ignorar arquivos com o nome** ficam de fora. O formulário mostra um caminho
de exemplo abaixo do campo.

Para encontrar o backup mais recente, o dispositivo olha as datas de modificação dos arquivos. Um arquivo com data mais
de 5 minutos no futuro não conta, porque a data veio de um relógio errado. Se todos os backups tiverem data no futuro, a
execução falha com uma mensagem sobre o relógio do dispositivo.

## Quando um backup está concluído {#when-a-backup-is-finished}

Um backup está concluído quando nada nele mudou durante **Concluído após ficar sem mudanças por**, 10 minutos por padrão:
nenhum arquivo foi adicionado, removido ou mudou de tamanho ou de data. Um backup que ainda está sendo gravado espera até
lá. Se os seus backups demoram e fazem pausas enquanto são gravados, defina um tempo maior.

Se um backup mudar enquanto está sendo enviado, a execução falha, e a próxima execução tenta de novo.

Depois do envio, o próprio servidor do Procy lista os arquivos do backup no bucket e compara a quantidade e o tamanho
deles com o que o dispositivo enviou. Só quando eles batem o backup conta como completo. Se o Procy não puder verificar
por um motivo passageiro, como um erro do Google, ele tenta de novo a cada 2 minutos, por até 24 horas. Uma diferença
real faz a execução falhar na hora.

## Quando é executado {#when-it-runs}

Um backup só é executado quando um agendamento do tipo **Backup** manda, ou quando alguém clica em **Executar agora**.
Ele nunca é executado sozinho.

No formulário, **Quando é executado** oferece:

* **Nestes dias**: em um horário, nos dias que você escolher, como às terças, quintas e sábados às 04:30.
* **Todos os dias**: em um horário, todos os dias.
* **Cron**: uma [expressão cron](/docs/automation/schedules/#cron-expressions).
* **Só “Executar agora”**: sem agendamento.

**Fuso horário** é por padrão o seu próprio fuso horário, ou o horário do servidor. Os horários seguem o horário de
verão desse fuso. Execute o backup uma hora ou mais depois do horário em que o dispositivo costuma terminar o backup dele.

Você também pode criar o agendamento na página **Agendamentos**: **Novo agendamento** e depois **Backup** em **O que
executar**. Ali você escreve o fuso horário na expressão cron, como `CRON_TZ=America/Chicago 30 4 * * 2,4,6` (veja [fusos
horários](/docs/automation/schedules/#time-zones)). Um agendamento pode executar um único backup, ou o backup de um
perfil de dispositivos em todos os dispositivos do perfil. Cada execução fica no histórico de execuções do agendamento.

Se a execução anterior ainda estiver em andamento quando o agendamento disparar de novo, essa execução do agendamento é
pulada. A execução pulada conta como falha assim que a execução em andamento tiver sido pedida há mais tempo que o
definido em **Enviar e-mail aos administradores quando nenhum backup chegar em**, ou 24 horas quando os alertas estão
desligados.

## Dispositivos offline e envios interrompidos {#offline-devices-and-interrupted-uploads}

* **O dispositivo está offline** quando a execução está prevista: a execução começa quando o dispositivo se conecta. O
  backup mostra **Aguardando o dispositivo**.
* **A conexão cai** durante o envio, ou o dispositivo ou o cliente reinicia: os arquivos grandes continuam de onde
  pararam. O Procy tenta de novo a cada 5 minutos até o backup estar completo.
* **Nada novo**: se o backup mais recente já foi copiado por uma execução anterior, a execução termina como **Nada
  novo**.
* **Um arquivo no bucket com outro conteúdo**: se um arquivo do backup já está no bucket com um conteúdo diferente, a
  execução falha. O Procy nunca o substitui.

## O que é mantido {#what-is-kept}

**O que manter** decide quais dos backups completos ficam no bucket. O Procy usa a hora em que cada backup chegou
completo ao bucket, não as datas no dispositivo: essa hora decide qual backup é o mais recente e a qual semana ele
pertence.

* **Um por semana, das últimas** tantas **semanas**: o backup mais recente de cada semana, para esse número das semanas
  mais recentes que têm um backup, incluindo esta. As semanas começam na segunda-feira, em UTC. O padrão é um por semana,
  das últimas 4 semanas.
* **Além dos últimos** tantos **backups**: os mais recentes, seja de qual semana for. Com 0 semanas, defina isto como 1
  ou mais.

Um backup pode contar para os dois. O backup mais recente é sempre mantido. Se o agendamento é executado mais de uma vez
por semana, o backup mais novo substitui o mais antigo daquela semana quando estiver completo.

O Procy exclui o resto logo depois que um novo backup está completo, e só então. Assim, quando os backups param de
chegar, nada é excluído.

* **Só o que o Procy copiou.** O Procy só exclui backups que ele mesmo copiou, na pasta do próprio backup. Os outros
  arquivos do bucket nunca são tocados.
* **Excluir um backup, ou alterar o local ou a pasta dele,** não exclui nada no bucket.
* **Uma exclusão que falha** é tentada de novo. Cada exclusão fica no log de auditoria.

### Menor que o normal {#smaller-than-usual}

Se o backup mais recente tiver menos da metade do tamanho do maior backup mantido desde o último aceito, o backup mostra
**Menor que o normal**, e os administradores recebem um e-mail. Assim, um backup que encolhe um pouco a cada execução
também é percebido. O Procy mantém o novo backup, mas não exclui nada até chegar um backup do tamanho normal.

Verifique se o dispositivo o fez certo, por exemplo se nada faltou. Se estiver certo, clique em **Aceitar** na página do
backup: o Procy então mantém e exclui backups como de costume.

## Alertas {#alerts}

Os e-mails vão para os administradores da organização, no idioma deles, uma vez a cada ocorrência:

* **Atrasado**: nenhum backup completo chegou durante **Enviar e-mail aos administradores quando nenhum backup chegar
  em**. O tempo é contado a partir do último backup completo, ou, antes do primeiro, a partir de quando o backup foi
  adicionado ou retomado.
* **Menor que o normal**: veja [acima](#smaller-than-usual).
* **Chegando de novo**: backups completos voltam a chegar depois de um atraso.

O formulário sugere o maior intervalo entre duas execuções do agendamento, mais um dia: 192 horas para um agendamento
semanal. Um backup em pausa não envia e-mails.

## Restaurar um backup {#restore-a-backup}

O Procy não restaura backups. Baixe um backup do bucket com o `gcloud` ou no console do Google Cloud.

Na página do backup, **Backups copiados** lista cada backup e o nome dele. No bucket, ele fica na pasta do local, depois
na pasta do backup e depois sob o nome dele:

```shell
gcloud storage ls gs://example-backups/web-01/Nightly/
gcloud storage cp --recursive gs://example-backups/web-01/Nightly/nightly_2026-12-28 ./restore/
```

Um backup que o Procy excluiu nos últimos 7 dias pode ser recuperado com a exclusão reversível:

```shell
gcloud storage ls --soft-deleted gs://example-backups/web-01/Nightly/**
gcloud storage restore gs://example-backups/web-01/Nightly/nightly_2026-12-14/** --async
```

{{< hint type=important >}}
**Teste uma restauração.** Um backup só vale tanto quanto a restauração. De vez em quando, baixe um backup para outra
máquina e verifique se o programa que o criou consegue lê-lo.
{{< /hint >}}

## Estados {#states}

| Estado | Significado |
| --- | --- |
| **Atualizado** | o último backup chegou |
| **Em execução** | procurando o backup mais recente e enviando |
| **Aguardando o dispositivo** | a execução começa quando o dispositivo estiver online |
| **Atrasado** | nenhum backup completo chegou a tempo. O dispositivo ainda está fazendo backups na pasta? |
| **Erro** | a última execução falhou; a mensagem diz por quê |
| **Menor que o normal** | veja [menor que o normal](#smaller-than-usual) |
| **Em pausa** | os agendamentos o ignoram e nenhum alerta é enviado até ele ser retomado |
| **Precisa atualizar o cliente** | o cliente Procy do dispositivo é anterior à 0.50.0 |
| **Nunca executado** | nenhum backup chegou ainda |

O menu do backup tem **Executar agora**, **Pausar** e **Retomar**, **Editar** e **Excluir**. **Excluir** para de copiar.
Os backups copiados até então ficam no bucket. Um backup que um agendamento executa não pode ser excluído até o
agendamento ser excluído ou alterado.

**Executar agora** não é possível enquanto o backup está pausado. **Pausar** encerra uma execução em andamento, como
falha.

## Backups em perfis de dispositivos {#backups-in-device-profiles}

Um [perfil de dispositivos](/docs/devices/device-profiles/#backups) pode dar a cada um dos seus dispositivos um backup.
Depois adicione para ele um agendamento do tipo **Backup** na página **Agendamentos**: ele é executado em todos os
dispositivos do perfil.

## Solução de problemas {#troubleshooting}

| Mensagem ou sintoma | O que fazer |
| --- | --- |
| "O bucket ainda não tem o rótulo da sua organização" (`bucket_not_marked`) | execute o comando do rótulo que o site mostra e salve de novo |
| O backup do dispositivo diz que o bucket não está marcado como desta organização | o rótulo foi removido depois. Defina-o de novo |
| "Este servidor não oferece a conta Google do Procy para locais de armazenamento." | use uma chave de conta de serviço, ou veja [as configurações do servidor](/docs/self-hosting/fine-tuning-the-server/#locations-without-a-key) |
| Nenhum local de armazenamento para escolher | é preciso um local com **Os dispositivos só podem adicionar arquivos** ativado. Ative-o, ou adicione um |
| "… is in the bucket with other content; it isn't replaced" | um arquivo com esse nome já está na pasta do backup. Escolha outra **Pasta no local** |
| "nothing in … matches …" | nenhum item corresponde a **Quais itens são backups**. Compare a pasta e o padrão com o exemplo do formulário |
| "every set is dated in the future …" | o relógio do dispositivo, ou as datas dos arquivos do backup, estão errados. Acerte o relógio |
| "the newest set, …, has no files" | o item mais recente é uma pasta vazia. Verifique se os backups do dispositivo funcionam |
| **Precisa atualizar o cliente** | [atualize o cliente](/docs/devices/client-pairing/#updating-clients) para 0.50.0 ou mais recente. Até lá, o backup fica salvo, mas não é executado |
| **Atrasado** | verifique se o dispositivo ainda grava backups na pasta e se o agendamento é executado |
| **Menor que o normal** | verifique o backup mais recente e depois clique em **Aceitar**, ou espere um backup do tamanho normal |
| "O Procy não pode excluir arquivos: backups antigos vão ficar" | dê à conta do Procy Storage Object Admin no bucket, ou à conta da chave Storage Object User |
| Recusado: "Não permitido pela configuração deste dispositivo" | a pasta ou o bucket não é permitido nas [configurações `[storage]`](/docs/devices/cloud-storage/#what-the-device-refuses) do dispositivo |

O log do dispositivo tem os detalhes: veja [logs](/docs/devices/cloud-storage/#logs).

## Quem pode {#who-may}

Todos que podem ver um dispositivo veem os backups dele. Só administradores os adicionam, alteram, executam, pausam,
aceitam e excluem, e criam agendamentos do tipo **Backup**. Veja [permissões](/docs/hosted/permissions-model/#cloud-storage).

## Pela API {#through-the-api}

Veja a [referência da API](/docs/api/) (*Cloud Storage*):

| Endpoint | O que faz |
| --- | --- |
| `GET`, `POST /backups`; `GET`, `PUT`, `DELETE /backups/{id}` | backups |
| `POST /backups/{id}/run`, `/pause`, `/resume`, `/accept` | Executar agora, Pausar, Retomar, Aceitar |
| `GET /backups/{id}/runs` | as últimas 100 execuções, das mais recentes para as mais antigas |
| `GET /backups/{id}/sets` | os backups que o Procy copiou, dos mais recentes para os mais antigos |
| `POST /schedules` com `"type": "backup"` | um agendamento que executa um backup |

```shell
curl -s -u 'you@example.com:<api-token>' -X POST https://procy.sh/api/v1/backups/<backup-id>/run
```
