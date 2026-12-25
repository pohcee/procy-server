---
title: "Primeiros passos no procy.sh"
weight: 10
slug: getting-started
source_hash: d55d6808fbcfa38dc04c19e1ee9648648cbf59bcbb035b64f40d0108bb19d713
---
{{< toc >}}

Esta página leva você do zero ao primeiro dispositivo conectado no Procy hospedado em [procy.sh](https://procy.sh): cadastre-se,
aguarde a análise da sua organização, adicione um dispositivo e convide a sua equipe. Se você opera o seu próprio servidor, comece pelo
[início rápido da auto-hospedagem](/docs/self-hosting/quick-start/).

{{< hint type=note title="Prévia" >}}
O Procy hospedado está em prévia. Recursos e planos podem mudar.
{{< /hint >}}

## 1. Cadastre-se {#1-sign-up}

1. Abra [procy.sh](https://procy.sh) e escolha **Iniciar teste grátis**.
2. Digite o **Nome da organização**. Normalmente é o nome da sua empresa ou equipe.
3. Escolha **Continuar com Google** ou **Continuar com Microsoft**. O provedor confirma o seu endereço de e-mail, então
   normalmente nenhuma confirmação é enviada. O Google funciona com endereços do Gmail e do Google Workspace, a Microsoft com contas corporativas ou
   de estudante.

Você se torna o primeiro administrador da organização. Toda organização começa com um teste grátis, e nenhuma forma de
pagamento é necessária para começar. Veja em [Faturamento e uso](/docs/hosted/billing-and-usage/) o que acontece quando o teste
termina.

{{< hint type=note >}}
Organizações novas [exigem SSO](/docs/hosted/organizations/#require-single-sign-on): os membros entram
com Google ou Microsoft, e ninguém nelas tem uma senha do Procy.

Com a Microsoft:

- Contas Microsoft pessoais (como endereços outlook.com ou hotmail.com) não podem ser usadas.
- O administrador Microsoft da sua organização talvez precise aprovar o Procy primeiro. A página então mostra um link para enviar
  a ele.
- Se a Microsoft não garantir o seu endereço, o Procy envia por e-mail um código para confirmá-lo.
{{< /hint >}}

## 2. Aguarde a análise {#2-wait-for-the-review}

Uma pessoa analisa cada organização nova antes de ela ser liberada. Isso mantém o serviço livre de abusos. Enviamos um e-mail quando a sua
organização estiver pronta. Até lá, você não consegue entrar nela.

Quando o e-mail chegar, acesse [procy.sh](https://procy.sh), escolha **Entrar** e entre do mesmo jeito que se cadastrou.

## 3. Adicione o seu primeiro dispositivo {#3-add-your-first-device}

Antes de começar, verifique se o dispositivo consegue alcançar o Procy. Todo o tráfego é de saída, mas firewalls e proxies rígidos
podem precisar das regras de [Requisitos de rede](/docs/hosted/network-requirements/).

1. Na interface web, abra **Dispositivos** e escolha **Adicionar dispositivo**.
2. Mantenha o ID e a senha gerados, ou digite um ID que faça sentido para você, e confirme.
3. A caixa de diálogo **Instalar cliente** se abre. Mantenha a URL de conexão como `https://connect.procy.sh` e escolha as opções
   do instalador que quiser. Veja [Opções do instalador](/docs/devices/install-and-run-a-client/#installer-options).
4. Copie o comando para Linux ou Windows e execute-o no dispositivo: no Linux como root e no Windows no PowerShell como
   Administrador.

Depois de alguns segundos, o dispositivo aparece na página **Dispositivos**. Selecione-o para ver os detalhes, executar um comando ou
abrir um túnel.

O comando de instalação contém um código de uso único que expira depois de uma hora. Se ele expirar, abra **Configurações → Credenciais de dispositivo**,
encontre o ID do dispositivo e escolha **Instalar cliente** no menu de ações dele para obter um novo comando. Para macOS e outros sistemas que o instalador
não cobre, veja [Instalar e executar um cliente Procy](/docs/devices/install-and-run-a-client/).

## 4. Convide a sua equipe {#4-invite-your-team}

1. Abra **Configurações → Usuários** e escolha **Convidar membro**.
2. Digite o endereço de e-mail da pessoa e escolha os [grupos de usuários](/docs/hosted/permissions-model/) dela. Os membros de
   **Administradores** podem fazer tudo. Dê às outras pessoas um grupo que conceda só o que elas precisam.
3. Peça que entrem em [procy.sh](https://procy.sh).

Quem já tem uma conta no Procy recebe um convite para aceitar depois de entrar. Um endereço novo recebe uma conta
na hora. Veja os detalhes em [Organizações e membros](/docs/hosted/organizations/).

## Próximos passos {#next-steps}

- Agrupe os seus dispositivos e controle quem pode acessá-los: [Quem pode acessar um dispositivo](/docs/devices/who-can-reach-a-device/),
  [grupos de dispositivos](/docs/devices/client-groups/) e o [modelo de permissões](/docs/hosted/permissions-model/).
- Acesse SSH, área de trabalho remota ou uma página web em um dispositivo: [Gerenciar túneis](/docs/remote-access/managing-tunnels/).
- Execute um comando em muitos dispositivos de uma vez: [Execução de comandos](/docs/automation/command-execution/).
- Automatize o Procy a partir de scripts: [Autenticação da API](/docs/api-and-cli/api-authentication/).
