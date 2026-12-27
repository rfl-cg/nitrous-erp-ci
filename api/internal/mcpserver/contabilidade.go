package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/contabilidade"
	"nitrous/api/internal/fiscal/pacote"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// Ferramentas do portal do contador (CT-01 a CT-07). Só o principal do tipo «contador» (token nct_, uma empresa por token) as usa, e o
// contador não usa nenhuma outra: a regra está em def. Chamam o mesmo service das rotas /contador. O contador nunca grava nada da
// empresa por aqui: só arquivos e o fechamento do período, nos limites que a empresa liberou.

type CompetenciaIn struct {
	Competencia string `json:"competencia,omitempty" jsonschema:"AAAA-MM; vazio: mês anterior"`
}

type MesIn struct {
	Mes string `json:"mes" jsonschema:"AAAA-MM"`
}

type ArquivosOut struct {
	Arquivos []contabilidade.ContabGeracao `json:"arquivos"`
}

type PacotesContadorOut struct {
	Pacotes []pacote.Pacote `json:"pacotes"`
}

type ValidarSPEDIn struct {
	ID       string `json:"id" doc:"Id do arquivo SPED" jsonschema:"id (uuid) do arquivo SPED em contador_listar_arquivos"`
	Validado bool   `json:"validado" jsonschema:"true = o contador validou o arquivo no PVA; false = desfaz o registro"`
	Recibo   string `json:"recibo,omitempty" jsonschema:"número do recibo de entrega (opcional, até 60 caracteres)"`
}

type RegrasContribOut struct {
	Regras []contabilidade.ContabRegraF100 `json:"regras"`
}

type CategoriasContribOut struct {
	Categorias []contabilidade.ContabCategoria `json:"categorias"`
}

type PendenciasIn struct {
	Competencia string `json:"competencia,omitempty" jsonschema:"AAAA-MM; vazio: todas"`
	Status      string `json:"status,omitempty" jsonschema:"aberta, respondida, resolvida ou abertas"`
}

type ResponderPendenciaIn struct {
	ID    string `json:"id" doc:"Id da pendência" jsonschema:"Id da pendência"`
	Texto string `json:"texto" minLength:"1" maxLength:"2000" jsonschema:"resposta à pendência (até 2000 caracteres)"`
}

type PendenciasOut struct {
	Pendencias []contabilidade.ContabPendencia `json:"pendencias"`
}

type FecharPeriodoIn struct {
	Competencia string `json:"competencia" jsonschema:"AAAA-MM; só mês encerrado"`
	Confirmar   bool   `json:"confirmar,omitempty" jsonschema:"fechar mesmo com avisos (consulte antes a resposta sem confirmar)"`
}

func addContabilidade(b *builder, d Deps) {
	b.em(acesso.IAFiscal)
	c := d.Contabilidade
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "contador_listar_carteira", Description: "Lista as empresas da carteira do contador (as que o convidaram e não revogaram) com o andamento do mês: notas, XML, SPED, pendências e período fechado.", Annotations: ro},
		func(ctx context.Context, in CompetenciaIn) (contabilidade.ContadorCarteira, error) {
			return c.ContadorCarteira(ctx, in.Competencia)
		})
	def(b, &mcp.Tool{Name: "contador_resumo_competencia", Description: "Resumo da empresa do token no mês: lojas (CNPJ, IE, regime), contagem de notas, situação do XML e do SPED, períodos fechados e arquivos já gerados.", Annotations: ro},
		func(ctx context.Context, in CompetenciaIn) (contabilidade.ContadorResumoEmpresa, error) {
			return c.Resumo(ctx, in.Competencia)
		})
	def(b, &mcp.Tool{Name: "contador_listar_arquivos", Description: "Arquivos gerados na competência (exportação contábil e SPED) com as pendências identificadas na verificação. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in CompetenciaIn) (ArquivosOut, error) {
			l, err := c.ListarGeracoes(ctx, in.Competencia)
			return ArquivosOut{Arquivos: l}, err
		})
	def(b, &mcp.Tool{Name: "contador_listar_pacotes", Description: "Histórico dos pacotes de XML da empresa (12 meses). Somente leitura.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (PacotesContadorOut, error) {
			l, err := c.ListarPacotes(ctx)
			return PacotesContadorOut{Pacotes: l}, err
		})
	def(b, &mcp.Tool{Name: "contador_contar_pacotes", Description: "Conta o que entra no pacote de XML do mês (NF-e, NFC-e e NFS-e emitidas, NF-e recebidas e eventos) e informa quantas notas não serão incluídas. Somente leitura, sem gerar nada.", Annotations: ro},
		func(ctx context.Context, in MesIn) (pacote.Contagem, error) { return c.ContarPacote(ctx, in.Mes) })
	def(b, &mcp.Tool{Name: "contador_ver_pacote", Description: "Devolve um pacote do histórico da empresa (progresso, situação e resultado). O ZIP só pode ser baixado pelo portal. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in IDIn) (pacote.Pacote, error) {
			//uid:ok erro por campo (apperr.Invalid com o nome do campo e texto próprio), não InvalidMsg «campo inválido»; mesmo padrão das outras contador_*
			id, err := uuid.Parse(in.ID)
			if err != nil {
				return pacote.Pacote{}, apperr.Invalid(map[string]string{"id": "Id inválido."})
			}
			return c.VerPacote(ctx, id)
		})
	def(b, &mcp.Tool{Name: "contador_gerar_pacote", Description: "Gera o pacote de XML do mês (ZIP com NF-e, NFC-e, NFS-e, eventos e resumo) em segundo plano; acompanhe por contador_listar_pacotes. O download é pelo portal.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in MesIn) (pacote.Pacote, error) { return c.GerarPacote(ctx, in.Mes) })
	def(b, &mcp.Tool{Name: "contador_gerar_exportacao", Description: "Gera a exportação contábil genérica (CSV: data, conta débito, conta crédito, valor, histórico) do mês, a partir das baixas e das notas.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in contabilidade.ContabExportacaoInput) (contabilidade.ContabGeracao, error) {
			return c.ExportarGenerico(ctx, in)
		})
	def(b, &mcp.Tool{Name: "contador_gerar_exportacao_layout", Description: "Gera a exportação dos lançamentos do mês no leiaute do Domínio Sistemas (layout «dominio»: lançamentos em lote, TXT Windows-1252) ou da Alterdata (layout «alterdata»: importação personalizada em texto), ou o CSV do mapeamento do plano de contas (layout «mapeamento»). Filtros opcionais: loja_id, inicio e fim (AAAA-MM-DD). Conta sem de-para ou sem código reduzido bloqueia o arquivo e é retornada na lista de pendências.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in contabilidade.ContabLayoutInput) (contabilidade.ContabGeracao, error) {
			return c.GerarLayout(ctx, in)
		})
	def(b, &mcp.Tool{Name: "contador_ver_config_exportacao", Description: "Códigos do contador para os layouts do Domínio e da Alterdata: histórico padrão por tipo, código da filial por loja, código dos centros de custo e código reduzido das contas do de-para, com as opções disponíveis. Somente leitura.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (contabilidade.ContabLayoutConfigOut, error) {
			return c.ConfigLayout(ctx)
		})
	def(b, &mcp.Tool{Name: "contador_salvar_config_exportacao", Description: "Grava os códigos do contador para os layouts (substitui a configuração inteira: leia antes com contador_ver_config_exportacao). Exige «Gerar arquivos» e a leitura do financeiro.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
		func(ctx context.Context, in contabilidade.ContabLayoutConfig) (contabilidade.ContabLayoutConfigOut, error) {
			return c.SalvarConfigLayout(ctx, in)
		})
	def(b, &mcp.Tool{Name: "contador_checar_sped", Description: "Checa o SPED EFD ICMS/IPI de uma loja e do mês SEM gerar arquivo: devolve as pendências (participante sem município, item sem NCM, nota sem CFOP/CST...) e a apuração do ICMS.", Annotations: ro},
		func(ctx context.Context, in contabilidade.ContabParamsSPED) (contabilidade.ContabGeracao, error) {
			return c.ChecarSPED(ctx, in)
		})
	def(b, &mcp.Tool{Name: "contador_gerar_sped", Description: "Gera o arquivo do SPED EFD ICMS/IPI (blocos 0, C, E, H e 9). Com a apuração do DIFAL e da ST ativada na loja, inclui o E200 (ST) e o C101 e E300 (DIFAL e FCP do destino), com guias por UF em «ufs» e ajustes em «ajustes». Com pendências bloqueantes não gera e devolve a lista. O arquivo é validado no PVA e transmitido pelo contador: o Nitrous não transmite.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in contabilidade.ContabParamsSPED) (contabilidade.ContabGeracao, error) {
			return c.GerarSPED(ctx, in)
		})
	def(b, &mcp.Tool{Name: "contador_checar_efd_contribuicoes", Description: "Checa a EFD Contribuições (PIS/Cofins, Lucro Real não cumulativo) do mês SEM gerar arquivo: devolve as pendências (CST fora do escopo, natureza da receita, CRC, contas) e a apuração de PIS e Cofins (contribuição, crédito, saldo, a recolher).", Annotations: ro},
		func(ctx context.Context, in contabilidade.ContabParamsContrib) (contabilidade.ContabGeracao, error) {
			return c.ChecarContribuicoes(ctx, in)
		})
	def(b, &mcp.Tool{Name: "contador_gerar_efd_contribuicoes", Description: "Gera o arquivo da EFD Contribuições (blocos 0, A, C, F, M, 1 e 9, leiaute 006). Com pendências bloqueantes não gera e devolve a lista. O contador valida no PVA e transmite: o Nitrous não transmite.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in contabilidade.ContabParamsContrib) (contabilidade.ContabGeracao, error) {
			return c.GerarContribuicoes(ctx, in)
		})
	def(b, &mcp.Tool{Name: "contador_categorias_contribuicoes", Description: "Categorias de pagamento do plano de contas (bloco F da EFD Contribuições) que podem receber crédito. Exige a leitura do financeiro. Somente leitura.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (CategoriasContribOut, error) {
			l, err := c.CategoriasContribuicoes(ctx)
			return CategoriasContribOut{Categorias: l}, err
		})
	def(b, &mcp.Tool{Name: "contador_regras_contribuicoes", Description: "Categorias já salvas para o crédito do bloco F da EFD Contribuições (conta, natureza da base de crédito e código da conta). Somente leitura.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (RegrasContribOut, error) {
			l, err := c.RegrasContribuicoes(ctx)
			return RegrasContribOut{Regras: l}, err
		})
	def(b, &mcp.Tool{Name: "contador_marcar_sped_validado", Description: "Registra que o SPED (ICMS/IPI ou Contribuições) já foi validado no PVA, com o recibo se houver. É apenas um registro: nada é transmitido nem enviado. Exige «Gerar arquivos».", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
		func(ctx context.Context, in ValidarSPEDIn) (contabilidade.ContabGeracao, error) {
			//uid:ok erro por campo (apperr.Invalid com o nome do campo e texto próprio), não InvalidMsg «campo inválido»; mesmo padrão das outras contador_*
			id, err := uuid.Parse(in.ID)
			if err != nil {
				return contabilidade.ContabGeracao{}, apperr.Invalid(map[string]string{"id": "Id inválido."})
			}
			return c.MarcarValidado(ctx, id, contabilidade.ContabValidacaoInput{Validado: in.Validado, Recibo: in.Recibo})
		})
	def(b, &mcp.Tool{Name: "contador_fechar_periodo", Description: "Fecha o mês na empresa (bloqueia vendas, compras, financeiro e estoque até o último dia). Sem «confirmar», se houver avisos (notas em digitação, SPED não gerado), devolve os avisos e não fecha. Ação de risco alto: confirme com a pessoa.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}},
		func(ctx context.Context, in FecharPeriodoIn) (contabilidade.ContabFecharOut, error) {
			return c.FecharPeriodo(ctx, contabilidade.ContabFecharInput{Competencia: in.Competencia, Confirmar: in.Confirmar})
		})
	// CT-06, CT-08 e CT-09
	def(b, &mcp.Tool{Name: "contador_ver_depara", Description: "De-para do plano de contas da empresa para o plano do contador: cada conta analítica e conta bancária com o código da conta do contador (vazio: sem de-para) e as contas de apoio (clientes, fornecedores, receita, impostos). Somente leitura.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (contabilidade.ContabDePara, error) { return c.DePara(ctx) })
	def(b, &mcp.Tool{Name: "contador_salvar_depara", Description: "Grava (ou remove, com código vazio) o código da conta do contador para contas da empresa e para as contas de apoio. Vale para os SPED e a exportação seguintes. Exige «Gerar arquivos» e a leitura do financeiro.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
		func(ctx context.Context, in contabilidade.ContabDeParaInput) (contabilidade.ContabDePara, error) {
			return c.SalvarDePara(ctx, in)
		})
	def(b, &mcp.Tool{Name: "contador_conferencia_icms", Description: "Apuração do ICMS do mês de uma loja (débitos, créditos, saldo credor, a recolher, ST destacada) e a conferência entre os cabeçalhos e os itens das notas. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in contabilidade.ConferenciaIn) (contabilidade.ContabConfICMS, error) {
			return c.ConferenciaICMS(ctx, contabilidade.ConferenciaQuery(in))
		})
	def(b, &mcp.Tool{Name: "contador_conferencia_pis_cofins", Description: "Apuração de PIS e Cofins do mês (contribuição, créditos, saldo anterior, a recolher), da empresa inteira, sem gerar arquivo. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in CompetenciaIn) (contabilidade.ContabConfContrib, error) {
			return c.ConferenciaContribuicoes(ctx, in.Competencia)
		})
	def(b, &mcp.Tool{Name: "contador_conferencia_cfop", Description: "Entradas e saídas do mês de uma loja agrupadas por CFOP e CST do ICMS, e por CST de PIS e Cofins. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in contabilidade.ConferenciaIn) (contabilidade.ContabConfCFOP, error) {
			return c.ConferenciaCFOP(ctx, contabilidade.ConferenciaQuery(in))
		})
	def(b, &mcp.Tool{Name: "contador_listar_divergencias", Description: "Divergências do cadastro e das notas que impedem ou prejudicam o SPED (nota sem natureza ou CFOP, NCM vazio, CST inválido para o regime, participante sem município, fornecedor sem IE, item sem CST de PIS/Cofins), com onde corrigir. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in contabilidade.ConferenciaIn) (contabilidade.ContabConfDivergencias, error) {
			return c.ConferenciaDivergencias(ctx, contabilidade.ConferenciaQuery(in))
		})
	// Visão da empresa (não é ferramenta do contador): mesma conferência, todas as lojas.
	def(b, &mcp.Tool{Name: "fiscal_divergencias_cadastro", Description: "Divergências do cadastro fiscal e das notas do mês (nota sem natureza ou CFOP, NCM vazio, CST inválido para o regime, fornecedor sem IE, item sem CST de PIS/Cofins, participante sem município), de todas as lojas, com onde corrigir. As mesmas checagens do SPED. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in contabilidade.DivergenciasQuery) (contabilidade.ContabConfDivergencias, error) {
			return c.DivergenciasEmpresa(ctx, in)
		})
	def(b, &mcp.Tool{Name: "contador_checklist_fechamento", Description: "Checklist do fechamento do mês: notas de entrada sem XML, notas sem compra lançada, extrato sem conciliar, de-para ausente, SPED com pendência, notas em digitação e pendências impeditivas, cada item com onde corrigir. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in CompetenciaIn) (contabilidade.ContabChecklist, error) {
			return c.Checklist(ctx, in.Competencia)
		})
	def(b, &mcp.Tool{Name: "contador_listar_pendencias", Description: "Pendências do contador com a empresa (com as mensagens). Filtre por competência e por status (aberta, respondida, resolvida ou abertas). Somente leitura.", Annotations: ro},
		func(ctx context.Context, in PendenciasIn) (PendenciasOut, error) {
			l, err := c.ListarPendencias(ctx, contabilidade.PendenciasQuery{Competencia: in.Competencia, Status: in.Status})
			return PendenciasOut{Pendencias: l}, err
		})
	def(b, &mcp.Tool{Name: "contador_criar_pendencia", Description: "Abre uma pendência para a empresa (a empresa recebe e-mail). Com «bloqueia», impede o SPED e o fechamento do mês até a baixa. Exige a liberação «Pendências com a empresa».", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in contabilidade.ContabPendenciaInput) (contabilidade.ContabPendencia, error) {
			return c.CriarPendencia(ctx, in)
		})
	def(b, &mcp.Tool{Name: "contador_responder_pendencia", Description: "Acrescenta uma mensagem a uma pendência (o outro lado recebe e-mail). A resposta do contador reabre a pendência; a da empresa a deixa «respondida» (uma impeditiva continua impedindo até o contador dar baixa).", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in ResponderPendenciaIn) (contabilidade.ContabPendencia, error) {
			//uid:ok erro por campo (apperr.Invalid com o nome do campo e texto próprio), não InvalidMsg «campo inválido»; trocar mudaria a resposta (regra 11)
			id, err := uuid.Parse(in.ID)
			if err != nil {
				return contabilidade.ContabPendencia{}, apperr.Invalid(map[string]string{"id": "Id inválido."})
			}
			return c.ResponderPendencia(ctx, id, contabilidade.ContabMsgInput{Texto: in.Texto})
		})
	def(b, &mcp.Tool{Name: "contador_resolver_pendencia", Description: "Dá baixa em uma pendência (libera o SPED e o fechamento se era a última impeditiva). Em pendência impeditiva, apenas quem a abriu pode dar a baixa.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
		func(ctx context.Context, in IDIn) (contabilidade.ContabPendencia, error) {
			//uid:ok erro por campo (apperr.Invalid com o nome do campo e texto próprio), não InvalidMsg «campo inválido»; trocar mudaria a resposta (regra 11)
			id, err := uuid.Parse(in.ID)
			if err != nil {
				return contabilidade.ContabPendencia{}, apperr.Invalid(map[string]string{"id": "Id inválido."})
			}
			return c.ResolverPendencia(ctx, id)
		})
}

var _ = uuid.Nil
var _ = apperr.Forbidden
