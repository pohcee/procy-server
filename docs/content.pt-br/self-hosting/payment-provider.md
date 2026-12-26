---
title: "Uso, planos e pagamentos (prévia)"
weight: 100
slug: payment-provider
source_hash: 12dcccded15187600560aabf44481f37340b92e4dd4011473e200cc4d09e41ce
---
{{< toc >}}

Meça o que cada organização usa, coloque as organizações em planos com limites e receba pagamentos pelo Stripe, em um servidor auto-hospedado com [organizações](/docs/self-hosting/multi-tenancy/). É assim que o [procy.sh](https://procy.sh) cobra (para os planos dele, veja [faturamento e uso](/docs/hosted/billing-and-usage/)); um servidor para a sua própria equipe não precisa disso.

{{< hint type=caution title="Prévia" >}}
Somente no [Postgres](/docs/self-hosting/postgres/). Cada parte vem desativada por padrão e se apoia na anterior: `[metering]` conta o uso, `[billing]` (precisa de `[metering]`) acrescenta planos, limites e períodos mensais, e `[billing] provider = "stripe"` acrescenta pagamentos. Um servidor sem elas não tem rotas, jobs nem tabelas de faturamento em uso.
{{< /hint >}}

Depois de ativar qualquer uma delas, execute `rportd migrate --grant-to <application role> --grant-device-to <device role>` mais uma vez: as roles precisam de direitos sobre as funções pelas quais o uso e o faturamento são gravados. Um processo cuja role não tenha esses direitos se recusa a iniciar.

Em um [cluster](/docs/self-hosting/postgres/#run-several-nodes), defina `[metering]` e `[billing]` em todos os processos, inclusive nos processos de dispositivos: eles contam os bytes dos túneis e aplicam os limites de transferência. Os jobs em segundo plano rodam em um nó de cada vez.

## Medição do uso {#usage-metering}

```toml
[metering]
  enabled = true
  flush_interval = "60s"          # com que frequência cada processo grava as suas contagens (de 5 s a 30 min)
  # hourly_retention = "2160h"    # uso por hora e transferência diária por dispositivo, padrão 90 dias (no mínimo 10)
  # daily_retention = "18600h"    # uso diário e dias-dispositivo, padrão 25 meses (no mínimo hourly_retention)
```

Cada processo conta por organização e por hora UTC:

| Métrica | O quê |
| --- | --- |
| `tunnel_bytes_to_user`, `tunnel_bytes_to_device` | tráfego de túneis, nos dois sentidos (porta, proxy HTTP, RDP/VNC, UDP) |
| `upload_bytes_to_devices` | os bytes que cada dispositivo lê de um envio (enviado a 100 dispositivos: contado 100 vezes) |
| `api_bytes_out` | as respostas da API às requisições da organização, incluindo websockets; não os arquivos estáticos |
| `jobs_command`, `jobs_script`, `jobs_library` | jobs que um dispositivo iniciou (um job para vários dispositivos conta uma vez por dispositivo) |
| `device_seconds`, `devices_peak` | dispositivos conectados, amostrados a cada 15 s: segundos-dispositivo por hora e o máximo ao mesmo tempo |
| dias-dispositivo | os dispositivos que tiveram uma sessão em cada dia UTC, uma vez por dispositivo, não importa quantos nós o viram |
| `monitoring_rows` | as medições armazenadas, contadas uma vez por dia |
| `stream_bytes_to_user` | a parte de `tunnel_bytes_to_user` que terminou no servidor e seguiu como `api_bytes_out` (veja abaixo) |
| `desktop_seconds` | áreas de trabalho remotas abertas no site, gravadas ou não |
| `recording_terminal_seconds`, `recording_desktop_seconds` | tempo gravado |
| `agent_calls` | chamadas de ferramentas de agentes de IA que foram executadas |
| `recording_terminal_bytes`, `recording_desktop_bytes` | gravações armazenadas, medidas pela manutenção horária: o maior valor do dia |
| `shared_storage_bytes` | bytes guardados no [armazenamento do Procy](/docs/self-hosting/fine-tuning-the-server/#procy-storage), medidos a cada hora: o maior valor do dia |
| `shared_storage_download_bytes`, `shared_storage_requests` | bytes baixados do armazenamento do Procy e requisições a ele, dos logs de uso do bucket |

Cada processo grava as suas contagens a cada `flush_interval`, com uma chave única, para que novas tentativas nunca contem duas vezes. Os processos de dispositivos as enviam pela sua caixa de saída.

Os administradores veem o uso da sua organização na página **Uso** (`GET /api/v1/usage?from&to&granularity= hour|day|month`); os operadores veem o de todas as organizações no console (`GET /api/v1/operator/usage`, e `/operator/organizations/{id}/usage`). Com a medição ativada, cada túnel na API também mostra os seus bytes até o momento.

Qual é a precisão:

* Os bytes são bytes de conteúdo: o enquadramento de TLS, websocket e SSH (cerca de 5–10 %) não é contado.
* Um processo que morre perde no máximo um intervalo de gravação de contagens, mais o que a sua caixa de saída não enviou. As perdas só fazem contar para menos.
* `devices_peak` é a maior contagem de um nó, não do cluster; os dias-dispositivo e `device_seconds` somam corretamente entre os nós.
* Os bytes armazenados são informados em byte-meses: o maior valor de cada dia dividido pelos dias do seu mês, somados. Um GiB mantido durante um mês inteiro é um GiB-mês, qualquer que seja o maior valor do mês. Um dia em que a manutenção não rodou conta como nada armazenado.
* Um nó 0.37 no cluster não conta nenhuma das novas métricas. Os fluxos que passam por ele contam duas vezes na estimativa de tráfego de saída até que todos os nós sejam atualizados.

### Estimativas de custo para operadores {#cost-estimates-for-operators}

A página de uso do operador estima quanto cada organização custa para você, como base para os seus preços. É uma estimativa somente para os operadores da plataforma: nada é cobrado com ela, e as organizações nunca veem as tarifas nem os custos.

```toml
[metering]
  enabled = true
  egress_cost_per_gib = 0.12              # USD por GiB que os servidores enviam para fora
  database_cost_per_gib_month = 0.17      # USD por GiB-mês no banco de dados: gravações de terminais
  object_cost_per_gib_month = 0.02        # USD por GiB-mês fora do banco de dados: gravações de áreas de trabalho,
                                          # armazenamento do Procy
  [metering.fixed_monthly_costs]          # USD por mês que nenhuma organização causa sozinha, mostrados à parte
    servers = 26.00
    database = 30.00
    load_balancer = 18.00
```

As tarifas não têm padrões: os preços variam por provedor e região, e uma tarifa chutada mostraria um custo errado. Uma parte sem tarifa não mostra custo, e o total também não, até você definir uma; na página, você também pode testar outras tarifas. `egress_cost_per_gib` usa `[billing] egress_cost_per_gib` como alternativa. Use os preços de tabela atuais do seu provedor, em USD, entre 0 e 1000. Os nomes dos custos fixos usam letras minúsculas, dígitos, espaços, `.`, `_` ou `-`; no máximo 20.

O que cada parte conta:

* **Tráfego de saída** é tudo o que os servidores enviam para fora, uma vez: os bytes dos túneis nos dois sentidos, os envios lidos pelos dispositivos e os bytes da API (o site, a API, `procy connect`), sem `stream_bytes_to_user`: os bytes de terminais, áreas de trabalho e unidades no site, do `procy connect` e das ferramentas HTTP dos agentes chegam do dispositivo, e o servidor os envia adiante como bytes da API, então somar os dois os contaria duas vezes. O tráfego entre nós e as cotas gratuitas não são levados em conta.
* **Banco de dados** são as gravações de terminais armazenadas, em GiB-meses.
* **Armazenamento de objetos** são as gravações de áreas de trabalho e os arquivos no armazenamento do Procy armazenados,
  em GiB-meses. Os downloads e as requisições do armazenamento do Procy são medidos, mas não têm tarifa aqui.

Os custos fixos são listados à parte e nunca distribuídos entre as organizações. A página exporta os números em CSV.

Voltar para a 0.37 não exige nada quanto à medição: as funções do banco de dados respondem como antes para todas as métricas que a 0.37 conhece, e a 0.37 ignora as novas métricas e as configurações de custo.

## Planos e limites {#plans-and-limits}

```toml
[billing]
  enabled = true
  provider = "none"                      # planos, limites e períodos sem pagamentos
  plans_file = "/etc/rport/plans.toml"   # privado: nomes, preços, franquias, tarifas
  overage_review_above = 100.00          # reter para um operador um mês fechado com mais excedente (USD) que isso
  # implausible_growth_factor = 20       # não limitar com base em uma hora que seja esse múltiplo da hora média do mês
  # egress_cost_per_gib = 0.13           # alternativa para [metering] egress_cost_per_gib
```

Quando o faturamento é ativado, toda organização sem registro de faturamento recebe um no plano gratuito, mas sem plano escolhido: ela é medida e exibida, sem limites de transferência, e o seu limite de dispositivos não é alterado. Depois que um operador define o plano dela, os limites do plano se aplicam, e o limite de dispositivos passa a seguir o plano. Um limite de dispositivos definido manualmente depois (`rportd org set-limit`) é mantido até o plano mudar. As novas organizações vindas do cadastro começam no teste.

### O arquivo de planos {#the-plans-file}

Os números são exemplos. Os tamanhos são `B`, `KiB` … `TiB` (ou `KB` … `TB`), as taxas são em bits por segundo (`kbit`, `Mbit`, `Gbit`), os preços são em USD. Chaves desconhecidas são recusadas.

```toml
free_plan = "free"            # as organizações sem registro ficam nele; sem preço, overage = "cap"

[trial]                       # o teste de uma nova organização; limitado assim até haver uma forma de pagamento cadastrada
  plan = "team"
  days = 14
  max_clients = 25
  transfer = "25GiB"

[[plan]]
  id = "free"
  name = "Free"
  max_clients = 10            # o limite de dispositivos segue o plano
  transfer_base = "10GiB"
  overage = "cap"             # o limite rígido se aplica em hard_cap por cento (padrão 100)
  tunnel_rate_limit = "2Mbit" # cada conexão de túnel, em cada sentido
  throttle_rate = "256kbit"   # acima do limite rígido

[[plan]]
  id = "team"
  name = "Team"
  base_price = 49.00          # por mês, inclui included_devices
  included_devices = 50
  price_per_device = 0.80     # cada dispositivo cobrável acima deles
  transfer_base = "250GiB"    # franquia = base + por dispositivo × dispositivos cobráveis
  transfer_per_device = "5GiB"
  overage = "bill"            # acima da franquia: overage_price_per_gib; sem limite rígido, a menos que haja um limite de gastos
  overage_price_per_gib = 0.20
  soft_cap = 80               # por cento: os administradores são notificados
  provider_prices = { base = "price_…", devices = "price_…", overage = "price_…" }   # somente Stripe
```

O catálogo público de planos para uma página inicial é `GET /api/v1/plans` (sem ids do provedor).

### Status de faturamento {#billing-status}

| Status | Cobrado | Observações |
| --- | --- | --- |
| `paying` | sim | o padrão; no plano gratuito, isso é nada |
| `trial` | não, até `trial_ends_at` | depois, pagante no mesmo plano com uma forma de pagamento; senão, o plano gratuito |
| `exempt` | nunca | exige um motivo; `exempt_limits = "plan"` mantém os limites do plano, `"none"` os remove |
| `comped` | não, até `comped_until` (o último dia gratuito) | depois, como um teste que termina |

Os operadores definem planos e status no console ou na CLI; cada alteração é gravada nos logs de auditoria de `_system` e da organização:

```shell
rportd org set-plan acme team
rportd org set-billing acme trial --trial-ends 2026-12-08
rportd org set-billing partner exempt --reason "reseller partner" --exempt-limits none
rportd org set-billing acme comped --comped-until 2027-03-31 --reason "launch customer"
rportd org lift-cap acme --until 2026-12-01      # ou --end, --extra-transfer 50GiB, --clear-fail-open
rportd org billing [acme]                        # todas as organizações, ou uma com os seus períodos fechados
rportd org approve-period acme 2026-11           # liberar um período retido
```

### Limites de transferência {#transfer-limits}

A cada 5 minutos, um nó compara a transferência deste mês de cada organização (bytes dos túneis nos dois sentidos mais bytes de envios) com a sua franquia:

| Estado | Quando | Efeito |
| --- | --- | --- |
| `normal` | abaixo do limite flexível | nenhum |
| `soft` | em `soft_cap` por cento | os administradores são notificados |
| `over` | acima de 100 % em um plano que cobra excedente | notificação; o excedente se acumula |
| `capped` | no limite rígido | notificação; túneis reduzidos a `throttle_rate`; novos túneis e envios recebem 403 `ERR_CODE_TRANSFER_LIMIT` |

O limite rígido é `hard_cap` por cento nos planos `cap` (Free, e testes sem forma de pagamento), e o limite de gastos da organização nos planos que cobram excedente. Os administradores definem um limite de gastos na página **Faturamento** (`PUT /api/v1/billing/spending-limit`).

As sessões dos dispositivos nunca são fechadas, e os túneis abertos nunca são cortados: comandos, scripts, agendamentos, monitoramento e atualizações continuam funcionando. Cada conexão de túnel também fica limitada ao `tunnel_rate_limit` do plano, por sentido e por nó. As notificações são enviadas por e-mail uma vez por tipo e por mês; os testes e os períodos de cortesia sem forma de pagamento são avisados 14 e 3 dias antes de terminarem.

**Em caso de dúvida, ele não bloqueia.** O limite rígido não é aplicado enquanto a medição estiver travada (o uso mais recente de uma organização tem mais de 2 horas), ou quando a última hora de uma organização movimentou mais de `implausible_growth_factor` vezes a sua hora média (no mínimo 10 GiB). O estado fica então `over`, com `fail_open` dizendo por quê. Um mês que não bloqueou dessa forma continua assim até que um operador o verifique e execute `rportd org lift-cap <id> --clear-fail-open`; os operadores recebem um e-mail uma vez por organização e por mês. Um processo que não consegue ler os limites mantém os últimos por uma hora e depois aplica somente as taxas por túnel.

### Períodos de faturamento {#billing-periods}

Duas horas depois do fim de um mês (UTC), ele é fechado para todas as organizações com quantidades congeladas: dispositivos cobráveis (a média das contagens diárias de dispositivos, arredondada para cima) e o dia de pico, a transferência por tipo, a franquia e o excedente (em GiB inteiros, arredondados para cima), e os valores pelos preços do plano. O primeiro mês é proporcional a partir do dia em que o faturamento começou. O uso que chega depois do fechamento é exibido, mas nunca cobrado. Um mês é fechado com o status e o plano que valiam no fim dele.

| Estado do período | Significado |
| --- | --- |
| `ready` | a ser cobrado |
| `held` | excedente acima de `overage_review_above`; aguarda a aprovação de um operador |
| `not_charged` | teste ou cortesia o mês inteiro, ou nada a cobrar |
| `never_charged` | isento |
| `reported` | enviado ao provedor de pagamento |

Os administradores veem o seu plano, o uso em relação à franquia e os períodos fechados na página **Faturamento** (`GET /api/v1/billing`, `/billing/periods`). Os operadores veem os de todas as organizações no console (`/api/v1/operator/billing…`). Os registros de faturamento de uma organização excluída são mantidos, desvinculados, para fins contábeis.

## Pagamentos com o Stripe {#payments-with-stripe}

Com `provider = "stripe"`, as organizações em um plano pago pagam pelo Stripe. O próprio uso registrado pelo servidor continua sendo a fonte da verdade: ele informa cada mês fechado ao Stripe, e o Stripe o transforma em uma fatura, recebe o dinheiro e calcula os impostos sobre vendas. As organizações isentas nunca são enviadas ao Stripe.

```toml
[billing]
  enabled = true
  provider = "stripe"
  plans_file = "/etc/rport/plans.toml"
  stripe_secret_key_file = "/run/secrets/stripe-key"          # chave secreta ou restrita
  stripe_webhook_secret_file = "/run/secrets/stripe-webhook"   # o segredo de assinatura do endpoint, whsec_…
  return_url = "https://procy.example.com/billing"             # o checkout e o portal voltam para cá
  # stripe_automatic_tax = true                                # Stripe Tax no checkout (ativado por padrão)
  # grace_days = 14                                            # serviço completo após um pagamento com falha
  # read_only_days = 14                                        # depois, somente leitura, e então a suspensão é proposta
```

Os segredos são lidos somente de arquivos, nunca do arquivo de configuração, do banco de dados ou da interface, e nunca são registrados em log. Em um cluster, somente os processos de API precisam das configurações do Stripe; os processos de dispositivos mantêm `provider = "none"`.

### Configurar o Stripe {#set-up-stripe}

O servidor cria clientes, sessões de checkout, sessões do portal e eventos de medidores. Ele nunca cria produtos, preços ou medidores; configure-os você mesmo:

1. **Medidores** (meters), um por métrica, com agregação *sum* e as chaves de payload padrão (`stripe_customer_id`, `value`): dispositivos extras (os dispositivos cobráveis acima dos incluídos no plano) e GiB de excedente. Todos os planos podem compartilhá-los.
2. **Preços** por plano: um preço base mensal licenciado e preços medidos para dispositivos extras e excedente, baseados nos medidores. Coloque os ids deles no `provider_prices` do plano.
3. **Um endpoint de webhook** em `https://<server>/api/v1/billing/webhook` com os eventos `checkout.session.completed`, `customer.subscription.created`, `customer.subscription.updated`, `customer.subscription.deleted`, `customer.subscription.trial_will_end`, `invoice.paid` e `invoice.payment_failed`. Fixe-o em uma versão da API da linha de versões do servidor (`2026-10-28.endive` ou uma versão `.endive` posterior): os eventos de outra linha são recusados com 400 e reenviados pelo Stripe.
4. **Um período de carência para a finalização de faturas** (Billing → Invoice settings) de **pelo menos 6 horas** (até 72) para as faturas do ciclo de assinatura com preços medidos. O uso só entra em uma fatura mensal se chegar antes de a fatura ser finalizada, por padrão uma hora depois do fim do mês; o servidor fecha o mês duas horas depois do fim e informa nos 15 minutos seguintes. Sem isso, o uso fica registrado no Stripe, mas não é faturado.
5. Os registros do **Stripe Tax** para onde você recolhe impostos, e o **portal do cliente** (formas de pagamento, faturas, ids fiscais, cancelamento). As mudanças de plano passam pelo servidor, para que os limites mudem junto com o preço.

### Como funciona {#how-it-works}

* **Checkout.** O administrador de uma organização escolhe um plano na página **Faturamento**. O servidor cria o cliente no Stripe e um checkout de assinatura, com o ciclo de faturamento ancorado no dia 1º do mês seguinte (UTC) e o primeiro mês parcial proporcional, com o Stripe Tax ativado e o endereço de cobrança e os ids fiscais coletados. Com uma assinatura ativa, um novo plano substitui os preços da assinatura na hora.
* **Uso cobrado depois.** Para cada período fechado pronto para cobrança, um evento de medidor por organização e métrica (dispositivos extras, GiB de excedente) com o identificador `procy:<organization>:<metric>:<YYYY-MM-01>`. Quantidades zero não são enviadas; os períodos retidos aguardam um operador.
* **Conciliação.** Diariamente, cada informe é comparado com o resumo de eventos de medidores do Stripe: igual é `confirmed`; nada depois de 6 horas é reenviado com o mesmo identificador; qualquer outra coisa é um `mismatch` para os operadores, nunca corrigido automaticamente.
* **Os webhooks** não têm sessão: o cabeçalho `Stripe-Signature` é verificado (tolerância de 5 minutos) antes de qualquer coisa ser interpretada. Cada id de evento é registrado na mesma transação que o aplica, então uma repetição não muda nada e uma falha é reenviada pelo Stripe. Eventos de assinatura fora de ordem são ignorados. As alterações são auditadas com o ator `billing:stripe` e o id do evento.
* **Cobrança de inadimplência.** Um pagamento com falha inicia `grace_days` de serviço completo e envia um e-mail aos administradores da organização. Depois disso, a organização fica **somente leitura**: os usuários entram e veem tudo, mas toda alteração é recusada com 403 `ERR_CODE_BILLING_READ_ONLY` (nada de novos jobs, túneis, envios ou alterações de configuração; as execuções agendadas são pausadas). Os dispositivos continuam conectados, os túneis abertos continuam ativos, e o portal do cliente continua funcionando. Após mais `read_only_days`, **a suspensão é proposta** aos operadores, que a confirmam. Um pagamento bem-sucedido restaura tudo na hora. Uma assinatura cancelada passa a organização para o plano gratuito, nunca para a suspensão.

### API {#api}

| Método | Caminho | Para |
| --- | --- | --- |
| `POST` | `/billing/webhook` | o Stripe (assinatura verificada, sem sessão) |
| `GET` | `/billing/payment` | administradores: assinatura, forma de pagamento, situação de atraso |
| `GET` | `/billing/invoices?limit` | administradores: as faturas mais recentes, com links para as páginas do Stripe |
| `POST` | `/billing/portal` | administradores: um link para o portal do cliente do Stripe |
| `POST` | `/billing/checkout` `{"plan": "team"}` | administradores: um link de checkout, ou o plano alterado no próprio lugar |
| `GET` | `/operator/billing/provider/accounts` | operadores: o cliente, a assinatura e a situação de cobrança de cada organização |
| `GET` | `/operator/billing/provider/reports?period=YYYY-MM` | operadores: o uso informado e a sua conciliação |
| `GET` | `/operator/billing/provider/stats` | operadores: os contadores de webhooks e de informes deste nó |
| `POST` | `/operator/billing/provider/accounts/{id}/restore` | operadores: sair do modo somente leitura sem um pagamento |
| `POST` | `/operator/billing/provider/accounts/{id}/confirm-suspension` | operadores: suspender uma organização cuja suspensão foi proposta |
