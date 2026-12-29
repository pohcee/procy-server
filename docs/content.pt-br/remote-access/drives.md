---
title: "Mapear uma unidade de rede"
weight: 8
slug: drives
source_hash: f5ae3de70ec118f7da72e95120fc8e81c49c78fc4565199e752cb26fcfddd57c
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** As unidades são novidade. Mantenha um backup dos arquivos importantes e [nos avise](https://github.com/pohcee/procy-cli/issues) se algo der errado.
{{< /hint >}}

Use uma pasta de um dispositivo, ou uma unidade compartilhada na rede dele, como uma unidade no seu computador Windows ou Linux. Os programas abrem e salvam arquivos ali como em qualquer outra unidade. O dispositivo não precisa de nenhuma porta aberta nem de software novo, e o servidor de arquivos também não.

| O que você mapeia | Como o servidor chega até lá |
| --- | --- |
| um disco ou uma pasta de um dispositivo Windows | pelo compartilhamento de arquivos do Windows no próprio dispositivo |
| uma pasta de um dispositivo Linux | pelo servidor SSH do dispositivo |
| uma unidade compartilhada (Windows, Samba, um NAS) | por meio de um dispositivo na mesma rede, inclusive um Linux |

Para copiar uma pasta de um dispositivo para um bucket do Google Cloud Storage, ou para transformar um bucket em uma
unidade no próprio dispositivo, veja [armazenamento em nuvem](/docs/remote-access/cloud-storage/). Para um só lugar que
toda a organização abre como unidade, sem um dispositivo no meio, veja [armazenamento compartilhado](/docs/remote-access/shared-storage/).

## Mapear uma unidade {#map-a-drive}

1. Abra o dispositivo e a aba **Arquivos → Unidades** dele. **Mapear unidade**, no topo da página, também leva até lá.
2. Clique em **Mapear como unidade** em um disco, uma pasta ou uma unidade compartilhada.
3. Copie o comando e execute-o no seu computador.

```shell
procy mount office-pc:C:/ P:
procy mount office-pc://nas/projects P:
procy mount web-01:/var/www ~/www
```

Na primeira vez em um computador, instale o `procy` e entre com `procy login`:

```text
curl -fsSL https://procy.sh/install-cli | bash      on Linux
irm https://procy.sh/install-cli.ps1 | iex          on Windows, in PowerShell
```

**Primeira vez neste computador?**, abaixo do comando, também mostra isso. No Windows, o instalador também instala o driver de unidades (WinFsp), para o qual o Windows pede um administrador. Mapear uma unidade não exige isso: faça-o em um prompt normal, porque o Explorador de Arquivos não mostra as unidades de um prompt aberto com "Executar como administrador".

Você entra com a [credencial](/docs/remote-access/terminal/#credentials) salva do dispositivo, ou o sistema pede um nome de usuário e uma senha.

**Você precisa ter:** a permissão `tunnels` e acesso ao dispositivo (veja [permissões](/docs/hosted/permissions-model/)).

Um dispositivo cujo `rport.conf` tem `accept_from_server = false` não aceita unidades, porque o próprio servidor Procy entra nos arquivos (veja [o que o dispositivo aceita](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). O botão **Mapear como unidade** dele fica desativado, e o `procy mount` para com "NAME doesn't accept connections made by the Procy server (its [connections] accept_from_server setting)." No Linux e no macOS, `procy sshfs NAME:/path ~/mountpoint` monta em vez disso uma pasta de um dispositivo com servidor SSH, criptografada do seu computador até o dispositivo. Para um dispositivo Windows, use `procy rdp NAME`: lá não é preciso SSH.

## Salvar uma unidade compartilhada {#save-a-shared-drive}

Clique em **Adicionar unidade compartilhada** na aba Unidades e informe o endereço dela, como `\\nas\projects`, e uma conta. Assim, outras pessoas a mapeiam com um clique e nunca veem a senha. Isso requer a permissão `vault`. Você pode limitar uma unidade compartilhada a um grupo de usuários e torná-la **somente leitura** para todos que a mapeiam com essa conta. As unidades abertas são encerradas em até um minuto quando você faz isso, ou quando a exclui.

## Dispositivos Windows {#windows-devices}

O compartilhamento de arquivos precisa estar ativado, e a conta precisa ter permissão para usá-lo. O Windows só abre discos inteiros (`C$`) para o Administrador integrado e para administradores de um domínio. Para outras contas, compartilhe a pasta de que você precisa e mapeie esse compartilhamento, ou defina `LocalAccountTokenFilterPolicy` no dispositivo, o que dá a todos os administradores locais dele plenos direitos pela rede.

Uma credencial RDP salva do dispositivo também abre os compartilhamentos do próprio dispositivo, então você não precisa de uma segunda.

## Salvamento e conexões interrompidas {#saving-and-broken-connections}

Um arquivo que você salva fica primeiro guardado no seu computador e é enviado alguns segundos depois. A aba Unidades mostra quantos arquivos estão **ainda não salvos**, e o `procy mounts` também.

* **Quando a conexão cai**, o programa se reconecta sozinho. O que você salvou nesse meio-tempo é enviado nesse momento.
* **Quando você desmapeia uma unidade**, o `procy unmount` espera até que tudo seja enviado. Com `--now`, ele não espera, e o restante é enviado quando você mapear a unidade de novo.
* **Quando o seu computador é desligado cedo demais**, o restante também é enviado quando você mapear a unidade de novo.
* **Quando outra pessoa alterou o arquivo** depois que o seu programa o leu, nada é sobrescrito: a sua versão é salva ao lado, como uma cópia com "conflict" no nome, e o mesmo acontece com os seus próximos salvamentos até você renomear ou excluir a cópia.
* **Quando um arquivo não pode ser salvo por alguns minutos**, ou a unidade precisa da sua senha, uma mensagem na sua tela avisa.

Um programa que leu a versão mais recente a substitui normalmente. Excluir um arquivo o exclui, mesmo que alguém o tenha alterado desde que você o viu.

O que outras pessoas alteram aparece em até meio minuto; em pastas enormes, em alguns minutos.

Abrir um arquivo que outro programa bloqueou pode falhar, e os bloqueios que você define não são vistos pelos outros. Não mantenha bancos de dados nem arquivos de dados do Outlook em uma unidade mapeada.

## Quem mapeou o quê {#who-has-mapped-what}

**Mapeadas agora**, na aba Unidades, lista as unidades de um dispositivo: quem as mapeou, em qual computador e o que ainda não foi salvo. Ali você pode desconectar as suas próprias unidades, e os administradores, as de todos. A página Túneis também as mostra: no
mapa, em cada dispositivo, e na lista quando você escolhe **Unidades**, com as [unidades na nuvem e cópias](/docs/remote-access/cloud-storage/#the-tunnels-page)
dos dispositivos.

O log de auditoria registra quem abriu e fechou uma unidade, e o nome e o tamanho de cada arquivo alterado por meio dela. Ele também informa quando um arquivo foi danificado porque o salvamento foi interrompido. Ele nunca registra o conteúdo de um arquivo, nem quais arquivos foram lidos.

## Segurança {#security}

* O conteúdo dos arquivos passa pelo servidor Procy, que não o armazena. Ele é criptografado entre o seu computador e o servidor, e entre o servidor e o dispositivo.
* Conexões com uma unidade compartilhada que não é nem assinada nem criptografada são recusadas, assim como contas de convidado. Um compartilhamento assinado, mas **não criptografado**, é marcado como tal: o dispositivo, e a rede entre ele e o servidor de arquivos, poderiam ler o que passa.
* O NFS ainda não é suportado. Mapeie a pasta de um dispositivo Linux que tenha montado o compartilhamento NFS.

## Configurações auto-hospedadas {#self-hosted-settings}

As unidades não precisam de configuração. Para alterar os limites, ou desativar as unidades:

```toml
[drives]
  #disabled = false
  ## ao mesmo tempo, neste processo, e de um usuário
  #max_drives = 50
  #max_per_user = 10
  ## de uma organização; sem isso, não há um limite próprio
  #max_per_organization = 10
```

Copiar arquivos ocupa até 30 MB de memória no `rportd` para cada unidade, e 60 MB no pior caso, com pastas muito grandes. Uma unidade ociosa quase não ocupa memória. Atrás de um proxy reverso, deixe os websockets em `/api/v1/ws/` ficarem abertos por bastante tempo, como para o [terminal](/docs/remote-access/terminal/#self-hosted-settings).
