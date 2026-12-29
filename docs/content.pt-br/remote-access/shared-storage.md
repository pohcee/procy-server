---
title: "Armazenamento compartilhado"
weight: 8
slug: shared-storage
source_hash: 58a97f9edd53cecd1b15f7df0e499346ae9a67e9ffbb61eb2b6ba6f691d385fe
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** O armazenamento compartilhado é novidade. As pessoas o abrem com o `procy` 1.16.0 ou mais recente. Se você
mesmo hospeda o Procy, ele requer o servidor 0.45.0 ou mais recente. Mantenha um backup dos arquivos importantes e
[nos avise](https://github.com/pohcee/procy-server/issues) se algo der errado.
{{< /hint >}}

O armazenamento compartilhado é um só lugar de armazenamento para toda a organização. Os dispositivos de todos os locais
físicos copiam pastas para ele, e as pessoas o abrem como unidade no próprio computador, em vez de mapear uma unidade em
cada dispositivo. Os arquivos de muitos locais acabam em um só lugar, continuam acessíveis enquanto um local está
offline e são uma cópia fora do local.

* **Dispositivos** copiam pastas para ele, cada um para a própria pasta, com as [cópias](/docs/remote-access/cloud-storage/#copies)
  do armazenamento em nuvem. Um dispositivo também pode tê-lo como [unidade na nuvem](/docs/remote-access/cloud-storage/#cloud-drives).
* **Pessoas** o abrem como unidade no próprio computador Windows ou Linux com [`procy mount shared`](#open-it-as-a-drive).
  O que elas podem ler e alterar é definido pelos grupos de usuários delas.

Ele é configurado por um administrador em **Configurações → Armazenamento em nuvem → Armazenamento compartilhado**. Ele
fica desativado até que um administrador o ative. Uma organização tem um armazenamento compartilhado.

## Para onde vão os seus arquivos {#where-your-files-go}

```text
 sites                                     Google Cloud
┌──────────────────────────┐              ┌──────────────────────────┐
│ device ── folder / NAS   │ ── HTTPS ──▶ │ shared storage           │
└──────────────────────────┘              │ (your bucket, or         │
┌──────────────────────────┐              │  Procy storage)          │
│ your computer:           │ ◀─ direct ─▶ │                          │
│ procy mount shared (S:)  │              └──────────────────────────┘
└──────────▲───────────────┘
           │ settings, short-lived access
    ┌──────┴──────┐
    │ Procy       │  never receives file contents
    └─────────────┘
```

Os arquivos vão diretamente entre os dispositivos ou os computadores das pessoas e o Google Cloud Storage; os servidores
do Procy nunca os recebem. O servidor guarda as configurações e as regras, e fornece um acesso de curta duração que o
Google limita às pastas certas. O Procy não criptografa os arquivos; o Google os criptografa em repouso. Eles são
arquivos comuns que outros programas e serviços de nuvem conseguem ler.

## Seu próprio bucket ou o armazenamento do Procy {#your-own-bucket-or-procy-storage}

O armazenamento compartilhado fica em um de dois lugares:

| Lugar | O que é | Quem paga |
| --- | --- | --- |
| **Seu próprio bucket** | um dos seus [locais de armazenamento](/docs/remote-access/cloud-storage/#set-up-a-bucket) que usa uma chave de conta de serviço, e opcionalmente uma pasta dentro dele | você paga o Google e mantém o controle |
| **Armazenamento do Procy** | uma pasta em um bucket que os operadores do servidor mantêm, com limite de tamanho, para organizações sem Google Cloud próprio | medido ([abaixo](#usage-and-costs)) |

**Seu próprio bucket**: locais com o acesso do próprio dispositivo não podem ser usados: os computadores das pessoas
não têm esse acesso. A pasta não pode ser uma que as cópias ou unidades na nuvem do local já usem, nem uma dentro ou em
volta dela, e nenhum outro local de armazenamento pode usá-la no mesmo bucket.

A conta de serviço do local também precisa de duas coisas no Google Cloud, para que o acesso das pessoas pare de
funcionar depois de 15 minutos:

* o papel **Criador de token de conta de serviço** (`roles/iam.serviceAccountTokenCreator`) nela mesma;
* a **API IAM Service Account Credentials** (`iamcredentials.googleapis.com`) ativada no projeto dela.

```shell
gcloud iam service-accounts add-iam-policy-binding procy-storage@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

Sem elas, as pessoas não conseguem abrir a unidade: a mensagem diz o que falta, e os administradores veem isso nas
configurações por 30 minutos. Cópias e unidades na nuvem nos dispositivos não precisam delas.

Enquanto o armazenamento compartilhado fica em um local de armazenamento, esse local não pode ser excluído, e o bucket,
a pasta e o acesso dele não podem ser alterados.

O **armazenamento do Procy** é oferecido quando o servidor o tem (no procy.sh, tem). Os operadores do Procy podem ler os
arquivos no armazenamento do Procy. Veja [privacidade](#security-and-privacy).

### Solicitar o armazenamento do Procy {#asking-for-procy-storage}

O armazenamento do Procy custa aos operadores do Procy por organização, por isso, no procy.sh e em outros servidores
com [operadores da plataforma](/docs/self-hosting/multi-tenancy/#operator-enabled-features), eles o ativam para cada
organização. Até que o façam, a configuração mostra **Ativado pelos operadores do Procy** e **Solicitar**:

1. Ative a chave (abaixo) para ver **Onde fica** e clique em **Solicitar**. Em **Mensagem** você pode escrever para que
   precisa dele.
2. Clique em **Enviar solicitação**. Os operadores recebem um e-mail. Você e os outros administradores recebem a
   resposta deles por e-mail.
3. Enquanto a solicitação está em aberto, a configuração mostra quando ela foi feita, e **Retirar**.

Se os operadores o ativarem, você pode escolhê-lo. Se recusarem, a resposta deles é exibida, com **Solicitar de novo**.
Somente administradores podem solicitar. Enquanto isso, você pode usar o seu próprio bucket.

## Ativar {#turn-it-on}

**Configurações → Armazenamento em nuvem → Armazenamento compartilhado**. Somente administradores podem alterá-lo; os
demais veem as configurações, somente leitura, com o próprio acesso e as próprias unidades abertas.

1. Ative a chave (**O armazenamento compartilhado está ativado**).
2. **Nome**: o nome da unidade que as pessoas veem. Padrão: "Armazenamento compartilhado".
3. **Onde fica**: **Armazenamento do Procy**, ou **Seu próprio bucket** com um **Local de armazenamento** e,
   opcionalmente, uma **Pasta no local**, como `shared/`.
4. Clique em **Salvar**.
5. Adicione regras em **Quem pode usar o armazenamento compartilhado** (abaixo). Até lá, somente administradores podem
   usá-lo.

## Quem pode usar o armazenamento compartilhado {#who-can-use-shared-storage}

O acesso é dado a [grupos de usuários](/docs/hosted/users/), com regras de pasta. Cada regra tem:

| Campo | O que é |
| --- | --- |
| **Grupo de usuários** | o grupo a que a regra se aplica |
| **Pasta** | uma pasta no armazenamento compartilhado, como `reports/`; vazia para **Tudo**. Uma regra vale para as pastas dentro dela |
| **Acesso** | **Somente leitura** ou **Leitura e escrita** |

Clique em **Adicionar regra**, preencha-a e clique em **Salvar regras**.

* **Administradores** sempre podem ler e gravar tudo. Os demais precisam de uma regra para um dos seus grupos de
  usuários. Sem ela, não têm acesso.
* **Uma pessoa em vários grupos** recebe cada pasta uma vez, com o acesso mais amplo que qualquer um dos seus grupos dá.
  Por exemplo, com `staff` **Somente leitura** em **Tudo** e `finance` **Leitura e escrita** em `reports/`, uma pessoa
  nos dois grupos pode alterar arquivos em `reports/` e só ler todo o resto.
* **Pastas que a pessoa não pode ver não aparecem** na unidade dela.
* **No máximo 10 pastas por pessoa.** O Google limita cada acesso a 10 pastas, então regras que dariam a alguma pessoa
  mais de 10 pastas, depois de juntadas, são recusadas. A mensagem diz o nome da pessoa: junte regras ou dê acesso a uma
  pasta mais ampla. Uma pasta não conta se estiver dentro de outra pasta da pessoa que já dá o mesmo acesso ou um mais
  amplo.
* Um grupo pode ter uma regra por pasta, e há no máximo 200 regras.
* Uma regra para um grupo que ainda não existe vale assim que ele existir.

**As alterações valem em até 15 minutos**, também nas unidades abertas: uma regra nova, uma regra removida, uma pessoa
removida de um grupo ou da organização.

## Abrir como unidade {#open-it-as-a-drive}

{{< hint type=note >}}
`procy mount shared` funciona no Linux (amd64 e arm64) e no Windows, como o [`procy mount`](/docs/api-and-cli/cli/#procy-mount).
Ele requer o `procy` 1.16.0 ou mais recente. No Windows não precisa de SSH, só do driver de unidades WinFsp, que o
[instalador para Windows](/docs/api-and-cli/cli/#procy-mount) do `procy` adiciona. No macOS ele avisa que não pode ser
montado ali.
{{< /hint >}}

Entre com [`procy login`](/docs/api-and-cli/cli/) e depois:

```shell
procy mount shared S:                     # Windows: como letra de unidade
procy mount shared ~/shared               # Linux: em uma pasta vazia
procy mount shared S: --read-only         # não alterar nada, nem onde você pode
procy mount shared S: --cache-size 20GB   # guardar neste computador mais do que você lê
procy mount                               # suas unidades, e como montar o armazenamento compartilhado, se você puder
procy unmount shared
```

| Opção | O que faz |
| --- | --- |
| `--read-only` | a unidade é somente leitura, independentemente do que as suas regras permitem |
| `--cache-size SIZE` | quanto do que foi só lido fica guardado neste computador, como `20GB`. Padrão: 10 GiB |
| `--at-login` | monta a unidade de novo sempre que você entra neste computador |

`procy mount` sem argumentos lista as suas unidades e, se o armazenamento compartilhado puder ser montado aqui e não
estiver, como fazer isso.

A unidade funciona como uma [unidade na nuvem](/docs/remote-access/cloud-storage/#how-it-behaves):

* **Salvamento.** Um arquivo é salvo primeiro no seu computador e, no armazenamento compartilhado, alguns segundos
  depois que você o salva. Os programas nunca esperam pela rede.
* **Leitura.** Os arquivos são lidos em partes, conforme os programas pedem, e guardados em um cache no seu computador.
* **Alterado por outra pessoa.** Se um arquivo foi alterado no armazenamento compartilhado depois que você o abriu, o
  seu salvamento não o substitui: ele vai para uma cópia ao lado com "conflict" no nome.
* **Pastas somente leitura.** Em uma pasta que você só pode ler, os programas não conseguem salvar: o sistema informa
  que a pasta é somente leitura. Um salvamento que aguardava envio quando o seu acesso diminuiu fica no seu computador,
  e `procy mounts` o mostra com "Read only: your access to shared storage lets you read this folder, not change it."
* **Interrupções.** Os arquivos que ainda não foram salvos no armazenamento compartilhado ficam no seu computador,
  também depois de uma reinicialização, e são salvos quando ele puder ser acessado de novo.

Não guarde nele bancos de dados, discos de máquinas virtuais nem arquivos que várias pessoas gravam ao mesmo tempo:
duas unidades não bloqueiam arquivos uma para a outra. Veja [não serve para tudo](/docs/remote-access/cloud-storage/#not-for-everything).

### O acesso é verificado a cada 15 minutos {#access-is-checked-every-15-minutes}

O seu computador recebe do servidor Procy um acesso que o Google limita às suas pastas: somente leitura onde você só
pode ler. O `procy` pede um acesso novo pelo menos a cada 15 minutos. Assim, quando uma regra é removida ou um
administrador desconecta você, isso vale em até 15 minutos:

* **Menos acesso:** salvar em uma pasta que você não pode mais alterar falha como somente leitura, e as pastas que você
  não pode mais ver somem.
* **Nenhum acesso:** a unidade diz "You have no access to shared storage" e para.
* **Mais de 10 pastas:** quando os seus grupos mudam de forma que você receberia mais de 10 pastas, a unidade não
  recebe mais acesso até que um administrador corrija as regras.
* **Desativado, ou não pode ser usado:** a unidade diz "Shared storage can't be used:" e o motivo do servidor, e para.
* **Desconectado por um administrador:** a unidade diz "An administrator ended this session of shared storage." e é
  desmontada.
* **Movido por um administrador:** a unidade diz "An administrator moved shared storage to another place. Mount
  it again: procy mount shared".

Em todos os casos, o que você salvou e ainda não pôde ser salvo no armazenamento compartilhado fica no seu computador,
na pasta do `procy` para a unidade. O `procy` diz quantos arquivos e onde, e os salva quando você monta o armazenamento
compartilhado de novo. Nada é descartado sem aviso.

## Unidades abertas {#open-drives}

O site mostra quem está com o armazenamento compartilhado aberto:

* **Configurações → Armazenamento em nuvem → Armazenamento compartilhado**, em **Unidades abertas**: quem, em qual
  computador, e se é somente leitura ou não. Administradores veem as de todos; os demais veem **Suas unidades abertas**.
* **Túneis**, na lista em **Unidades**: cada unidade aberta é uma linha **Armazenamento compartilhado** com o computador
  da pessoa, **Aberto em um computador** ou **Aberto em um computador, somente leitura**. No mapa, o armazenamento
  compartilhado é a nuvem dos dispositivos que copiam para ele ou o têm como unidade na nuvem; as unidades nos
  computadores das pessoas só aparecem na lista.

Administradores podem **Desconectar** uma unidade. A unidade se fecha em até 15 minutos; os arquivos que ainda não
foram salvos ficam naquele computador. Uma unidade da qual não se tem notícia há 30 minutos (o computador dela pode
estar em repouso ou desligado) aparece como **Sem notícias há algum tempo**. Ela continua listada por até 7 dias, já
que o computador pode voltar com ela, então os administradores ainda podem desconectá-la nesse meio-tempo.

## Cópias e unidades na nuvem nos dispositivos {#copies-and-cloud-drives-on-devices}

Os dispositivos copiam para o armazenamento compartilhado com as cópias do armazenamento em nuvem. Abra o dispositivo, a
aba **Arquivos → Armazenamento em nuvem** dele, clique em **Adicionar cópia** e escolha o armazenamento compartilhado (ele tem o
nome que você deu) em **Para**. A pasta dele tem como padrão `devices/<nome do dispositivo>/<última parte da pasta>/`,
então cada dispositivo copia para a própria pasta. Todas as direções funcionam: **Enviar**, **Baixar** e **Nos dois
sentidos**. Um dispositivo também pode ter o armazenamento compartilhado, ou uma pasta dentro dele, como **unidade na
nuvem**.

* **Somente administradores** adicionam cópias e unidades na nuvem, como em qualquer local de armazenamento. Eles leem
  e gravam todo o armazenamento compartilhado, então nenhuma regra é necessária.
* **Um dispositivo alcança só as pastas das próprias cópias e unidades na nuvem** no armazenamento compartilhado, não o
  resto dele. Isso é mais restrito do que nos seus outros locais de armazenamento, onde um dispositivo alcança o local
  inteiro.
* **No máximo 10 pastas por acesso.** Um dispositivo recebe um acesso para as pastas que só lê e outro para as pastas em
  que escreve. Se um deles tiver mais de 10 pastas, ele cobre, em vez disso, a pasta que contém todas elas, como
  `devices/<nome do dispositivo>/`.
* **Elas seguem o armazenamento compartilhado.** Cópias e unidades apontam para o armazenamento compartilhado, não para
  um bucket: quando um administrador o move, elas usam o lugar novo.
* Os dispositivos precisam do cliente Procy 0.44.0 ou mais recente, como no armazenamento em nuvem. Um dispositivo com
  `allowed_buckets` nas [configurações](/docs/devices/cloud-storage/#the-settings) precisa permitir o bucket do
  armazenamento compartilhado.

## O limite de tamanho (armazenamento do Procy) {#the-size-limit-procy-storage}

No armazenamento do Procy, cada organização tem um limite de tamanho: 10 GB, a menos que os operadores definam outro.
**Configurações → Armazenamento em nuvem → Armazenamento compartilhado** mostra quanto dele está em uso.

* **Os administradores recebem um e-mail** quando 80% estão em uso e quando ele está cheio.
* **Quando está cheio**, pessoas e dispositivos ainda podem ler, e excluir arquivos para liberar espaço, mas nada novo
  pode ser gravado até que arquivos sejam excluídos ou os operadores aumentem o limite. Novos salvamentos em uma unidade
  falham, como em um disco cheio. Os salvamentos que já aguardavam ficam no computador, `procy mounts` os mostra com
  "Shared storage is full", e eles são salvos quando houver espaço de novo. As cópias que enviam aguardam com "O
  armazenamento do Procy está cheio, então esta cópia aguarda" para arquivos novos e alterados, ainda repassam as
  exclusões e recomeçam sozinhas assim que houver espaço. As cópias de download continuam.
* **O limite é flexível.** Os arquivos vão direto para o Google, então o Procy só fica sabendo depois quanto foi
  gravado. O que as unidades nos computadores das pessoas, e as cópias e unidades na nuvem dos dispositivos, informam
  ter gravado conta para o limite na hora, em minutos; a contagem horária da pasta corrige isso depois. Assim, uma
  organização pode passar um pouco do limite antes que a gravação pare.
* Só contam os arquivos que estão lá; arquivos excluídos que ainda podem ser restaurados não contam.

Novas gravações são recusadas pelo procy 1.16.1 e posteriores e pelos clientes Procy 0.45.0 e posteriores, que ainda
excluem. Os mais antigos recebem acesso somente leitura enquanto ele está cheio: também não podem excluir, e as cópias
de envio deles mostram erros até que haja espaço.

O seu próprio bucket não tem limite no Procy, e o Procy não o conta: o Google cobra por ele.

## Restaurar arquivos excluídos {#restore-deleted-files}

Um arquivo que foi excluído ou sobrescrito pode ser restaurado enquanto o bucket o mantiver. No armazenamento do Procy,
são 7 dias (em um servidor auto-hospedado, o tempo que os operadores dele definirem). No seu próprio bucket, é o tempo
que a configuração de [exclusão reversível](/docs/remote-access/cloud-storage/#2-keep-deleted-files-for-a-while) dele
indicar.

Administradores: **Configurações → Armazenamento em nuvem → Armazenamento compartilhado → Excluídos recentemente**,
**Mostrar arquivos excluídos**. Informe uma **Pasta** para ver só essa pasta. Cada arquivo mostra o tamanho, quando foi
excluído e por quantos dias mais pode ser restaurado. Clique em **Restaurar**: o arquivo volta com o nome dele. Um
arquivo que tenha esse nome agora nunca é substituído: a restauração é recusada com "A file with this name exists now:
rename or delete it first." O mesmo acontece quando você restaura um arquivo que já foi restaurado.

No seu próprio bucket, a chave do local precisa das permissões `storage.objects.list` e `storage.objects.restore`. O
papel `roles/storage.objectUser` de [configurar um bucket](/docs/remote-access/cloud-storage/#3-give-access) tem as
duas.

## Mudar onde ele fica {#change-where-it-lives}

Escolha outro lugar e clique em **Salvar**. **Mover o armazenamento compartilhado?** diz o que acontece:

* **Nenhum arquivo é movido.** O lugar novo começa vazio, a menos que já tenha arquivos. Copie os arquivos você mesmo
  se precisar deles lá.
* **As cópias** recomeçam no lugar novo, como cópias novas. Cópias com **Espelhar** e **Nos dois sentidos** param e
  perguntam antes de excluir qualquer coisa (elas ficam [retidas](/docs/remote-access/cloud-storage/#held-a-run-that-would-delete-a-lot)
  com um índice novo).
* **As unidades na nuvem nos dispositivos** usam o lugar novo a partir do próximo acesso.
* **As unidades abertas nos computadores das pessoas** param em até 15 minutos e pedem para ser montadas de novo.
* **Ao sair do armazenamento do Procy**, os arquivos dele são excluídos após 30 dias, a menos que você escolha o
  armazenamento do Procy de novo antes disso.

Clique em **Mover** para continuar.

## Desativar {#turn-it-off}

Desative a chave e clique em **Salvar**. Unidades e cópias perdem o acesso a ele. Os arquivos no seu próprio bucket
continuam lá. No armazenamento do Procy, **Desativar o armazenamento compartilhado?** pergunta antes: os arquivos dele
são excluídos após 30 dias, a menos que você o ative de novo antes disso.

As configurações mostram a data em que os arquivos no armazenamento do Procy são excluídos, também quando a pasta está
vazia. Uma pasta nunca é excluída enquanto a organização usa o armazenamento do Procy: enquanto o armazenamento
compartilhado está ativado nele e os operadores do Procy o mantêm ativado para a organização. Se a exclusão não puder
ser programada no momento em que você move ou desativa o armazenamento compartilhado, sua alteração é salva mesmo
assim, e a exclusão é programada em até uma hora.

## Quando a organização é excluída {#when-the-organization-is-deleted}

Quando a organização é [excluída](/docs/hosted/organizations/#delete-your-organization), os arquivos dela no
armazenamento do Procy são excluídos 30 dias depois. O Procy nunca esvazia o seu próprio bucket: os arquivos dele
continuam seus.

Os operadores também podem desativar o armazenamento do Procy para uma organização. Os administradores recebem um
e-mail, pessoas e dispositivos não conseguem mais acessar os arquivos, e os arquivos são excluídos após 30 dias, a menos
que o armazenamento do Procy seja ativado de novo antes disso.

## Segurança e privacidade {#security-and-privacy}

* **O conteúdo dos arquivos vai diretamente entre os dispositivos ou os computadores das pessoas e o Google Cloud
  Storage; os servidores do Procy nunca o recebem.** Ele é criptografado com HTTPS no caminho.
* **O acesso é limitado pelo Google.** Os computadores das pessoas e os dispositivos recebem tokens de acesso que o
  Google limita às pastas que eles podem usar, e à leitura onde só podem ler. Os tokens das pessoas param de funcionar
  depois de 15 minutos, também se forem copiados do computador, então uma regra removida ou uma desconexão vale em até
  15 minutos. Os tokens dos dispositivos duram até uma hora, como nas outras cópias deles; o servidor envia novos.
* **Armazenamento do Procy.** Os arquivos no armazenamento do Procy são guardados no Google Cloud Storage nos Estados
  Unidos, não são criptografados pelo Procy (o Google os criptografa em repouso), podem ser lidos pelos operadores do
  Procy, nunca são usados para mais nada, podem ser restaurados por 7 dias após a exclusão e são excluídos 30 dias
  depois que a sua organização é excluída ou desativa o armazenamento do Procy. Mover o armazenamento compartilhado para
  fora do armazenamento do Procy conta como desativá-lo. O Procy conta quanto cada organização armazena e baixa a partir
  dos próprios logs de acesso do bucket. Em um servidor auto-hospedado, o bucket fica onde os operadores dele o
  colocarem. Quando o armazenamento do Procy falha, as pessoas, os dispositivos e os administradores recebem uma
  mensagem geral, como "Procy storage can't make your token at the moment; try again shortly". Os detalhes, que podem
  citar a conta dos operadores ou trazer a mensagem do Google, vão só para o log do servidor.
* **Seu próprio bucket.** A chave dele é guardada criptografada no [cofre](/docs/automation/vault/) da organização e
  nunca vai para um dispositivo ou computador. O Procy nunca exclui os seus arquivos nele, nem quando o armazenamento
  compartilhado é desativado ou a organização é excluída.
* **Quem pode.** Administradores configuram o armazenamento compartilhado, as regras e as cópias dele, restauram
  arquivos e desconectam unidades. Os demais recebem só o que as regras dos seus grupos dão. Veja
  [permissões](/docs/hosted/permissions-model/#shared-storage).
* **O log de auditoria** registra cada alteração das configurações e das regras, cada unidade aberta, fechada ou
  desconectada, cada restauração e quando a exclusão do armazenamento do Procy foi agendada, cancelada e feita. Ele
  nunca contém um token ou uma chave.

## Uso e custos {#usage-and-costs}

No armazenamento do Procy, o Procy mede por organização o máximo armazenado em um dia, os bytes baixados e as
requisições. Eles aparecem na [página Uso](/docs/hosted/billing-and-usage/#the-usage-page). O seu próprio bucket não é
contado: o Google cobra por ele, como no [armazenamento em nuvem](/docs/remote-access/cloud-storage/#costs). O
armazenamento compartilhado não passa dados pelo Procy, então não conta para a sua transferência.

## Pela API {#through-the-api}

Veja a [referência da API](/docs/api/) (*Shared Storage* e *Features*):

| Endpoint | O que faz |
| --- | --- |
| `GET`, `PUT /shared-storage` | as configurações; `GET` também diz o que quem chama pode fazer |
| `GET`, `PUT /shared-storage/rules` | as regras |
| `GET`, `POST /shared-storage/sessions`; `PUT`, `DELETE /shared-storage/sessions/{id}` | unidades abertas; o `DELETE` de um administrador desconecta uma |
| `POST /shared-storage/token` | acesso de curta duração para uma unidade aberta (o que o `procy` usa) |
| `GET /shared-storage/deleted`; `POST /shared-storage/deleted/restore` | arquivos excluídos recentemente, e restaurar um |
| `GET /features`; `POST`, `DELETE /features/{key}/requests` | recursos que os operadores ativam, e solicitar um |

Cópias e unidades na nuvem no armazenamento compartilhado usam o id de local `shared` na
[API do armazenamento em nuvem](/docs/remote-access/cloud-storage/#through-the-api).

## Servidores auto-hospedados {#self-hosted-servers}

O armazenamento compartilhado nos buckets próprios das suas organizações precisa do [armazenamento em
nuvem](/docs/self-hosting/fine-tuning-the-server/#cloud-storage), e o servidor precisa alcançar
`iamcredentials.googleapis.com`. Para oferecer o armazenamento do Procy, você mantém um bucket para ele: veja
[armazenamento do Procy](/docs/self-hosting/fine-tuning-the-server/#procy-storage). Defina o `procy_token_account` dele,
para que os tokens das pessoas parem de funcionar depois de 15 minutos. Em um servidor
com operadores da plataforma, eles ativam o armazenamento do Procy por organização; veja [recursos ativados pelo
operador](/docs/self-hosting/multi-tenancy/#operator-enabled-features). Um servidor sem operadores o oferece a todas as
organizações.
