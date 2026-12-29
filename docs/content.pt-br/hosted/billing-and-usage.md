---
title: "Faturamento, planos e uso"
weight: 50
slug: billing-and-usage
source_hash: d58ff828478d1c59e258f7844155590b10a4e3f45f07a58845d7573996553097
---
{{< toc >}}

Esta página explica os planos do Procy hospedado, o teste grátis, como você paga e o que a página Uso mostra. Ela é para
administradores de organizações no procy.sh. Só os membros de **Administradores** veem as páginas **Faturamento** e **Uso**.
Servidores auto-hospedados não têm faturamento, a menos que o operador o configure; veja
[Pagamentos com Stripe](/docs/self-hosting/payment-provider/).

{{< hint type=note title="Prévia" >}}
O Procy hospedado está em prévia. Planos e preços podem mudar.
{{< /hint >}}

## Planos {#plans}

Os planos e preços atuais estão na página inicial do [procy.sh](https://procy.sh). Um plano define:

- um **preço mensal**, que inclui um certo número de dispositivos, mais um preço para cada dispositivo acima disso;
- o máximo de dispositivos que você pode registrar;
- uma **franquia de transferência**: quantos dados os túneis e os envios de arquivos podem movimentar por mês;
- o que acontece além da franquia: em alguns planos você paga pela transferência extra (**excedente**), em outros a transferência
  tem um teto.

O teste inclui todos os recursos: dispositivos, comandos, scripts, túneis, agendamentos, o cofre e membros da equipe.

### O que conta como dispositivo {#what-counts-as-a-device}

Um dispositivo conta em um dia (UTC) se esteve conectado em qualquer momento desse dia. Dispositivos registrados que nunca
se conectam não contam. Os seus **dispositivos faturáveis** do mês são a média das contagens diárias, arredondada para cima, então um
dispositivo ligado só em parte do mês custa só uma parte do mês.

### O que conta como transferência {#what-counts-as-transfer}

Transferência é o que os seus túneis carregam nos dois sentidos, mais os arquivos que você envia aos dispositivos. Comandos, scripts,
agendamentos, monitoramento e a própria interface web não contam.

O [armazenamento em nuvem](/docs/remote-access/cloud-storage/) também não conta, e não custa nada no Procy: os arquivos
dele vão diretamente entre os seus dispositivos e o seu próprio bucket do Google Cloud Storage, nunca passam pelo Procy.
O Google cobra de você o bucket, as solicitações a ele e o tráfego de saída dele.

### Armazenamento do Procy {#procy-storage}

O [armazenamento compartilhado](/docs/remote-access/shared-storage/) no **armazenamento do Procy** fica em um bucket que
o Procy mantém, por isso é medido por organização: o máximo armazenado em cada dia, os bytes baixados dele e as
requisições a ele. Esses números serão cobrados; como e a que preço ainda não foi decidido, e nada é cobrado por eles
agora. O armazenamento compartilhado no seu próprio bucket não é medido: o Google cobra por ele. Nenhum dos dois conta
para a transferência.

## O teste grátis {#the-free-trial}

Toda organização nova começa com um teste grátis. Você não precisa de uma forma de pagamento para começar. A página de faturamento mostra
quantos dias faltam, e um banner lembra os administradores 14 dias e 3 dias antes do fim.

Quando o teste termina:

- com uma forma de pagamento cadastrada, a organização continua no plano e é cobrada mensalmente;
- sem uma, ela passa para o plano gratuito, com limites menores. Nada é excluído. Os dispositivos além do limite do plano
  gratuito não conseguem se conectar até você escolher um plano.

## Pagar pelo Procy {#pay-for-procy}

Os pagamentos passam pela [Stripe](https://stripe.com). O Procy nunca vê os dados do seu cartão.

Abra **Uso e faturamento → Faturamento** na navegação. Ali você pode:

- **Adicionar forma de pagamento**: abre o checkout da Stripe. Quando ele termina, a sua assinatura começa.
- **Alterar plano**: digite o ID do plano da tabela de preços, por exemplo `team`. O plano e os limites dele mudam
  na hora.
- **Gerenciar pagamento**: abre o portal do cliente da Stripe. Atualize o cartão, veja e baixe faturas ou cancele.

A cobrança é mensal. O preço base é cobrado antecipadamente. Dispositivos extras e excedente de um mês são faturados no
início do mês seguinte. Cada mês é fechado duas horas depois de terminar, e as quantidades dele ficam congeladas: um uso que
chega depois aparece na página Uso, mas nunca é cobrado.

Se você cancelar, a organização passa para o plano gratuito no fim do período de faturamento. Nada é excluído.

### Limite de gastos {#spending-limit}

Em um plano que cobra excedente, você pode definir um **Limite de gastos** na página Faturamento: o máximo de excedente que você quer pagar
em um mês. Atingi-lo funciona como um teto de transferência (veja abaixo). Deixe vazio para não ter limite.

## Quando você atinge a franquia de transferência {#when-you-reach-the-transfer-allowance}

| Onde você está | O que acontece |
| --- | --- |
| 80% da franquia | Os administradores veem um banner. Nada é limitado. |
| 100%, em um plano com excedente | Os administradores veem um banner. O excedente começa a contar. Nada é limitado. |
| O teto (plano com teto ou limite de gastos atingido) | Novos túneis e envios são recusados até o mês seguinte. Os túneis abertos continuam ativos, mas ficam mais lentos. |

Aconteça o que acontecer, **os dispositivos continuam conectados**. Comandos, scripts, agendamentos e monitoramento continuam funcionando, e os
túneis abertos nunca são cortados. Os limites são zerados no início de cada mês (UTC). Para continuar imediatamente, aumente o seu limite
de gastos ou mude para um plano maior.

## Se um pagamento falhar {#if-a-payment-fails}

A Stripe tenta o pagamento de novo. O Procy envia um e-mail aos administradores e mostra um banner para eles.

1. **Os primeiros 14 dias:** tudo continua funcionando. Use **Gerenciar pagamento** para pagar.
2. **Os 14 dias seguintes:** a organização fica **somente leitura**. Você pode entrar e ver tudo, mas alterações, novas
   tarefas, túneis e envios são recusados, e os agendamentos ficam pausados. Os dispositivos continuam conectados, e os túneis abertos continuam ativos.
3. **Depois disso:** a organização pode ser suspensa. Ninguém consegue entrar, e os dispositivos não conseguem se conectar.

Pagar a fatura em atraso restaura tudo na hora.

## A página Uso {#the-usage-page}

**Uso e faturamento → Uso**, na navegação, mostra o que a sua organização usou em um mês. Escolha o mês no topo. Ela é atualizada
a cada poucos minutos.

- **Transferência**: transferência de túneis e envios, em relação à sua franquia.
- **Dispositivos faturáveis**: a contagem faturável até agora, com o dia de pico e o máximo de dispositivos conectados ao mesmo tempo.
- **Tarefas executadas** e **Envios para dispositivos**.
- **Transferência diária**: transferência por dia UTC, dividida em dados para você, dados para os dispositivos e envios.
- **Dispositivos com mais transferência**: os dispositivos que mais movimentaram dados neste mês. Use para descobrir o que consumiu a
  franquia.
- **Também medido**: dispositivos-dia, horas de dispositivos conectados e medições de monitoramento. Esses itens não são cobrados.
- **Armazenamento do Procy**, se a sua organização o usa: **Armazenamento do Procy, máximo armazenado**,
  **Armazenamento do Procy, baixado** e **Armazenamento do Procy, requisições**. Os seus próprios buckets não são
  contados aqui.

A transferência é contada em bytes de carga útil. O overhead de criptografia e de protocolos não é contado.
