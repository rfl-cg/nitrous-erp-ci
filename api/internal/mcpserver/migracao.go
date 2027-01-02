package mcpserver

import (
	"context"
	"encoding/base64"
	"maps"
	"slices"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/migracao"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
)

type PreviaMigracaoIn struct {
	Tipo             string            `json:"tipo" jsonschema:"conteúdo da planilha: pessoas, itens, saldos ou contas"`
	Arquivo          string            `json:"arquivo,omitempty" jsonschema:"nome do arquivo, com a extensão .csv ou .xlsx (padrão: planilha.csv)"`
	ConteudoCSV      string            `json:"conteudo_csv,omitempty" jsonschema:"o texto do CSV (separador ; ou ,), com a linha de cabeçalho"`
	ConteudoBase64   string            `json:"conteudo_base64,omitempty" jsonschema:"o arquivo .xlsx ou .csv em base64 (use no lugar de conteudo_csv)"`
	Mapeamento       map[string]string `json:"mapeamento,omitempty" jsonschema:"coluna da planilha → campo do Nitrous; vazio: o mapeamento sugerido pelos nomes das colunas"`
	Papel            string            `json:"papel,omitempty" jsonschema:"pessoas: cliente, fornecedor ou transportadora"`
	TipoItem         string            `json:"tipo_item,omitempty" jsonschema:"itens: produto ou servico"`
	LojaID           string            `json:"loja_id,omitempty" jsonschema:"saldos: id da loja (vazio: a loja ativa)"`
	TipoConta        string            `json:"tipo_conta,omitempty" jsonschema:"contas: receber ou pagar"`
	ContaBancariaID  string            `json:"conta_bancaria_id,omitempty" jsonschema:"contas: id da conta bancária (vazio: a primeira da loja)"`
	FormaPagamentoID string            `json:"forma_pagamento_id,omitempty" jsonschema:"contas: id da forma de pagamento (vazio: a primeira disponível)"`
	PlanoContaID     string            `json:"plano_conta_id,omitempty" jsonschema:"contas: id da conta do plano (vazio: a padrão)"`
}

func addMigracao(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "previa_migracao_gestaoclick", Description: "Prévia da migração de uma planilha do GestãoClick (pessoas, itens, saldos de estoque ou contas em aberto): executa a importação completa e a desfaz,  " +
		"dizendo quantas linhas entrariam, quantas atualizariam o que já existe e quais têm erro (linha, coluna e motivo). Não salva nada: a importação definitiva é feita pelo assistente 'Migrar do GestãoClick' no sistema. " +
		"Ordem da migração: pessoas, itens, saldos, contas.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in PreviaMigracaoIn) (migracao.PreviaMigracao, error) {
			dados := []byte(in.ConteudoCSV)
			if in.ConteudoBase64 != "" {
				var err error
				if dados, err = base64.StdEncoding.DecodeString(in.ConteudoBase64); err != nil {
					return migracao.PreviaMigracao{}, apperr.InvalidMsg("conteudo_base64 inválido")
				}
			}
			nome := in.Arquivo
			if nome == "" {
				nome = "planilha.csv"
			}
			p := migracao.ParametrosMigracao{Papel: in.Papel, TipoItem: in.TipoItem, TipoConta: in.TipoConta}
			for _, c := range []struct {
				destino **uuid.UUID
				valor   string
				campo   string
			}{
				{&p.LojaID, in.LojaID, "loja_id"},
				{&p.ContaBancariaID, in.ContaBancariaID, "conta_bancaria_id"},
				{&p.FormaPagamentoID, in.FormaPagamentoID, "forma_pagamento_id"},
				{&p.PlanoContaID, in.PlanoContaID, "plano_conta_id"},
			} {
				var err error
				if *c.destino, err = uidPonteiro(c.valor, c.campo); err != nil {
					return migracao.PreviaMigracao{}, err
				}
			}
			return d.Migracao.PreviaDireta(ctx, migracao.Tipo(in.Tipo), nome, dados, in.Mapeamento, p)
		})
	addMigracaoAPI(b, d)
}

// ---------- I-21: migração pela API oficial do GestãoClick ----------

type StatusMigracaoGCIn struct {
	ExecucaoID string `json:"execucao_id,omitempty" jsonschema:"id (uuid) de uma execução para ver o andamento e os primeiros erros; vazio: a conexão e as últimas execuções"`
}

type StatusMigracaoGCOut struct {
	Conexao   migracao.ConexaoGC    `json:"conexao" jsonschema:"a conexão (os tokens nunca são devolvidos)"`
	Recursos  []migracao.RecursoGC  `json:"recursos" jsonschema:"o que é possível migrar, na ordem de execução"`
	Execucoes []migracao.ExecucaoGC `json:"execucoes" jsonschema:"as últimas execuções (ou apenas a solicitada)"`
}

type ConferirMigracaoIn struct {
	ExecucaoID string `json:"execucao_id,omitempty" jsonschema:"id da execução; vazio: a última"`
}

type MigracaoGCIn struct {
	Recursos       []string          `json:"recursos" maxItems:"500" jsonschema:"chaves dos recursos (veja status_migracao_gestaoclick_api), ex.: clientes, produtos, estoque, contas_receber, vendas"`
	MapaLojas      map[string]string `json:"mapa_lojas,omitempty" jsonschema:"id (uuid) da loja no GestãoClick → id da loja do Nitrous; vazio: o mapa salvo na conexão"`
	HistoricoDesde string            `json:"historico_desde,omitempty" jsonschema:"AAAA-MM-DD: histórico a partir deste dia (vazio: tudo)"`
	ContasDesde    string            `json:"contas_desde,omitempty" jsonschema:"contas em aberto: AAAA-MM-DD; entram as vencidas a partir deste dia e as a vencer (as mais antigas constam apenas no histórico). Vazio: 90 dias antes de hoje"`
	Desmarcadas    []string          `json:"contas_desmarcadas,omitempty" maxItems:"5000" jsonschema:"contas em aberto: ids (GestãoClick, veja a revisão da prévia) das vencidas já pagas; não entram em aberto"`
	Sobrescrever   bool              `json:"sobrescrever_editados,omitempty" jsonschema:"ao executar novamente: importar a versão do GestãoClick também para registros alterados ou excluídos no Nitrous (a alteração feita no Nitrous é perdida); padrão: não"`
	PreviaID       string            `json:"previa_id,omitempty" jsonschema:"apenas na prévia: id devolvido com status «lendo»; consulta o andamento sem iniciar outra"`
}

func (in MigracaoGCIn) entrada() (migracao.ExecucaoGCInput, error) {
	out := migracao.ExecucaoGCInput{Recursos: in.Recursos, Opcoes: migracao.OpcoesGC{HistoricoDesde: in.HistoricoDesde, ContasDesde: in.ContasDesde, ContasDesmarcadas: in.Desmarcadas, SobrescreverEditados: in.Sobrescrever}}
	if len(in.MapaLojas) > 0 {
		out.MapaLojas = map[string]uuid.UUID{}
		for _, k := range slices.Sorted(maps.Keys(in.MapaLojas)) { // ordem fixa: o erro é sempre o da menor loja (ROB-80)
			//uid:ok erro por campo (mapa_lojas) com texto próprio «Use o id (uuid) da loja do Nitrous.»
			id, err := uuid.Parse(in.MapaLojas[k])
			if err != nil {
				return out, apperr.Invalid(map[string]string{"mapa_lojas": "Use o id (uuid) da loja do Nitrous."})
			}
			out.MapaLojas[k] = id
		}
	}
	return out, nil
}

type ContarMigracaoGCIn struct {
	Recursos   []string `json:"recursos,omitempty" maxItems:"500" jsonschema:"chaves dos recursos; vazio: todos"`
	SoEditados bool     `json:"so_editados,omitempty" jsonschema:"em vez de contar no GestãoClick, conta o que já foi migrado e está alterado ou excluído no Nitrous (o que «sobrescrever» substitui)"`
}

// ---------- MCP-07b: o resto da migração ----------

type HistoricoMigracaoIn struct {
	Tipo      string `json:"tipo,omitempty" jsonschema:"venda, orcamento, compra, nfe, nfce, nfse, nfe_entrada, recebimento, pagamento, receber_aberto ou pagar_aberto (em aberto no GestãoClick e não conferidas); vazio: todos"`
	PessoaID  string `json:"pessoa_id,omitempty" jsonschema:"apenas os documentos desta pessoa (uuid)"`
	De        string `json:"de,omitempty" jsonschema:"AAAA-MM-DD, a partir deste dia"`
	Ate       string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD, até este dia"`
	Busca     string `json:"busca,omitempty" jsonschema:"busca livre (número, chave, pessoa, descrição)"`
	Pagina    int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	PorPagina int    `json:"por_pagina,omitempty" jsonschema:"itens por página (padrão 50, máximo 200)"`
}

type MapaLojasMigracaoIn struct {
	MapaLojas map[string]string `json:"mapa_lojas" jsonschema:"id da loja no GestãoClick → id (uuid) da loja do Nitrous; loja fora do mapa não é migrada (veja status_migracao_gestaoclick_api)"`
}

// RelatorioCSVOut é o relatório de erros (CSV) de uma migração, como texto.
type RelatorioCSVOut struct {
	Arquivo  string `json:"arquivo" jsonschema:"nome sugerido do arquivo"`
	Conteudo string `json:"conteudo" jsonschema:"o CSV (UTF-8) com linha, coluna, campo, identificação e motivo de cada erro"`
}

// DesfazerMigracaoIn escolhe o recurso e a loja da prévia do «Desfazer a importação».
type DesfazerMigracaoIn struct {
	Recurso string `json:"recurso" jsonschema:"estoque, contas_receber ou contas_pagar"`
	LojaID  string `json:"loja_id" jsonschema:"id da loja do Nitrous (listar_lojas)"`
}

func addMigracaoAPI(b *builder, d Deps) {
	b.em(acesso.IASistema)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "status_migracao_gestaoclick_api", Description: "Mostra a conexão com a API oficial do GestãoClick (se os tokens estão salvos e testados, as lojas e o mapa de lojas; os tokens nunca são exibidos), " +
		"o que é possível migrar e as últimas execuções com o andamento por recurso. Com execucao_id, mostra apenas aquela, com os primeiros erros.", Annotations: ro},
		func(ctx context.Context, in StatusMigracaoGCIn) (StatusMigracaoGCOut, error) {
			out := StatusMigracaoGCOut{Recursos: d.Migracao.RecursosGC(), Execucoes: []migracao.ExecucaoGC{}}
			var err error
			if out.Conexao, err = d.Migracao.ObterConexaoGC(ctx); err != nil {
				return out, err
			}
			if in.ExecucaoID != "" {
				//uid:ok erro por campo (apperr.Invalid com o nome do campo e texto próprio), não InvalidMsg «campo inválido»; trocar mudaria a resposta (regra 11)
				id, err := uuid.Parse(in.ExecucaoID)
				if err != nil {
					return out, apperr.Invalid(map[string]string{"execucao_id": "id inválido"})
				}
				x, err := d.Migracao.ObterExecucaoGC(ctx, id)
				out.Execucoes = append(out.Execucoes, x)
				return out, err
			}
			l, err := d.Migracao.ListarExecucoesGC(ctx)
			if len(l) > 5 {
				//texto:ok fatia de execuções, não texto
				l = l[:5]
			}
			out.Execucoes = l
			return out, err
		})
	def(b, &mcp.Tool{Name: "previa_migracao_gestaoclick_api", Description: "Prévia da migração pela API do GestãoClick: conta os registros de cada recurso no GestãoClick, quantos já foram migrados, e executa a primeira página de cada um " +
		"em uma transação revertida (o que seria incluído, atualizado, ficaria aguardando um cadastro e os erros). Não salva nada nos cadastros. Em leituras grandes, retorna o status «lendo»: chame novamente com os mesmos recursos e o previa_id. Exige os tokens guardados e testados na tela Migrar do GestãoClick › Conectar pela API.", Annotations: ro},
		func(ctx context.Context, in MigracaoGCIn) (migracao.PreviaGC, error) {
			if in.PreviaID != "" {
				id, err := uidOpcional(in.PreviaID, "previa_id")
				if err != nil {
					return migracao.PreviaGC{}, err
				}
				p, err := d.Migracao.ObterPreviaGC(ctx, id)
				return migracao.MascararPrevia(p), err
			}
			e, err := in.entrada()
			if err != nil {
				return migracao.PreviaGC{}, err
			}
			p, err := d.Migracao.PreviaGC(ctx, e)
			return migracao.MascararPrevia(p), err
		})
	def(b, &mcp.Tool{Name: "contar_migracao_gestaoclick_api", Description: "Quanto há de cada recurso no GestãoClick (lojas vinculadas): produtos (o que existe nas duas lojas é contado uma vez), clientes, fotos, contas em aberto de qualquer idade etc. Somente leitura; consome a cota de requisições do GestãoClick.", Annotations: ro},
		func(ctx context.Context, in ContarMigracaoGCIn) (migracao.TotaisGC, error) {
			if in.SoEditados {
				return d.Migracao.ContarEditadosGC(ctx, in.Recursos)
			}
			return d.Migracao.ContarGC(ctx, in.Recursos)
		})
	def(b, &mcp.Tool{Name: "conferir_migracao", Description: "Mostra a última conferência salva da migração do GestãoClick pela API (somente leitura, não executa nada): por recurso, o total na origem × o total no Nitrous × erros e ignorados; " +
		"na completa, também o saldo de estoque por loja (quantidade e custo), as contas em aberto (quantidade e valor) e os clientes ativos. As diferenças vêm como lista de registros com o motivo (nomes mascarados, sem CPF/CNPJ). " +
		"Com execucao_id, a última daquela execução. Se não houver nenhuma, use iniciar_conferencia_migracao. Para corrigir, use «Reprocessar só estes» na tela Migrar do GestãoClick.", Annotations: ro},
		func(ctx context.Context, in ConferirMigracaoIn) (migracao.Conferencia, error) {
			f := migracao.FiltroConferencias{ExecucaoID: in.ExecucaoID}
			f.PerPage = 1
			if _, err := uidOpcional(in.ExecucaoID, "execucao_id"); err != nil {
				return migracao.Conferencia{}, err
			}
			l, err := d.Migracao.ListarConferencias(ctx, f)
			if err != nil {
				return migracao.Conferencia{}, err
			}
			if len(l.Items) == 0 {
				return migracao.Conferencia{}, apperr.NotFound("Conferência da migração (rode iniciar_conferencia_migracao)")
			}
			return d.Migracao.ObterConferencia(ctx, l.Items[0].ID)
		})
	def(b, &mcp.Tool{Name: "previa_desfazer_migracao_gestaoclick", Description: "O que «Desfazer a importação» faria agora para um recurso (estoque, contas_receber ou contas_pagar) e uma loja do Nitrous, sem gravar nada: quantos registros importados do GestãoClick serão desfeitos, " +
		"quantos não podem ser (produto com outro movimento; conta baixada, alterada ou vinculada) e o motivo de cada um. Desfazer só é feito pela tela Migrar do GestãoClick, com o nome da loja digitado e o motivo.", Annotations: ro},
		func(ctx context.Context, in DesfazerMigracaoIn) (migracao.DesfazerPrevia, error) {
			loja, err := uid(in.LojaID, "loja_id")
			if err != nil {
				return migracao.DesfazerPrevia{}, err
			}
			p, err := d.Migracao.PreviaDesfazer(ctx, migracao.DesfazerAlvo{Recurso: in.Recurso, LojaID: loja})
			return migracao.MascararDesfazer(p), err
		})
	def(b, &mcp.Tool{Name: "iniciar_conferencia_migracao", Description: "Executa a conferência completa da migração do GestãoClick pela API (lê toda a origem, verifica contagens e valores e salva o relatório em PDF e CSV). " +
		"Não altera os dados migrados. Com execucao_id, confere aquela execução; vazio: a última concluída. Requer escopo mcp:write; veja o resultado em conferir_migracao.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in ConferirMigracaoIn) (migracao.Conferencia, error) {
			ex, err := uidPonteiro(in.ExecucaoID, "execucao_id")
			if err != nil {
				return migracao.Conferencia{}, err
			}
			return d.Migracao.Conferir(ctx, ex)
		})
	def(b, &mcp.Tool{Name: "iniciar_migracao_gestaoclick_api", Description: "Inicia a migração pela API do GestãoClick em segundo plano (uma por vez na empresa): cadastros, estoque por loja, contas em aberto e o histórico " +
		"(só para consulta). A reexecução não gera duplicidade. Salva cadastros, saldos e contas definitivamente: confirme com o usuário e execute a prévia antes. Acompanhe com status_migracao_gestaoclick_api. Requer escopo mcp:write.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in MigracaoGCIn) (migracao.ExecucaoGC, error) {
			e, err := in.entrada()
			if err != nil {
				return migracao.ExecucaoGC{}, err
			}
			return d.Migracao.IniciarExecucaoGC(ctx, e)
		})
	def(b, &mcp.Tool{Name: "listar_historico_migracao_gestaoclick", Description: "Histórico importado do GestãoClick (vendas, orçamentos, compras, notas e financeiro quitado), apenas para consulta, com a nota vinculada pela chave quando o XML já foi importado no Fiscal. Filtros por tipo, pessoa e período.", Annotations: ro},
		func(ctx context.Context, in HistoricoMigracaoIn) (httpapi.Page[migracao.HistoricoGC], error) {
			if _, err := uidPonteiro(in.PessoaID, "pessoa_id"); err != nil {
				return httpapi.Page[migracao.HistoricoGC]{}, err
			}
			return d.Migracao.ListarHistoricoGC(ctx, migracao.FiltroHistoricoGC{ListParams: httpapi.ListParams{Q: in.Busca, Page: in.Pagina, PerPage: in.PorPagina},
				Tipo: in.Tipo, PessoaID: in.PessoaID, De: in.De, Ate: in.Ate})
		})
	def(b, &mcp.Tool{Name: "relatorio_migracao_gestaoclick_api", Description: "O relatório de erros de uma migração pela API do GestãoClick, em CSV (linha, coluna, campo, identificação e motivo). Use o id de status_migracao_gestaoclick_api. O CSV pode trazer a identificação (nome, código) das linhas que falharam, como na rota HTTP, atrás de migracao.executar.", Annotations: ro},
		func(ctx context.Context, in IDIn) (RelatorioCSVOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return RelatorioCSVOut{}, err
			}
			conteudo, nome, err := d.Migracao.RelatorioExecucaoGC(ctx, id)
			return RelatorioCSVOut{Arquivo: nome, Conteudo: string(conteudo)}, err
		})
	def(b, &mcp.Tool{Name: "cancelar_migracao_gestaoclick_api", Description: "Cancela a migração pela API do GestãoClick em andamento: a página em execução é concluída e a migração é interrompida. O que já foi importado é mantido, e retomar_migracao_gestaoclick_api continua do ponto de parada.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (migracao.ExecucaoGC, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return migracao.ExecucaoGC{}, err
			}
			return d.Migracao.CancelarExecucaoGC(ctx, id)
		})
	def(b, &mcp.Tool{Name: "retomar_migracao_gestaoclick_api", Description: "Retoma, da página em que parou, uma migração pela API do GestãoClick interrompida ou cancelada. Volta a salvar efetivamente cadastros, saldos e contas: sempre exige a aprovação de uma pessoa. Acompanhe com status_migracao_gestaoclick_api.", Annotations: escrita},
		func(ctx context.Context, in IDIn) (migracao.ExecucaoGC, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return migracao.ExecucaoGC{}, err
			}
			return d.Migracao.RetomarExecucaoGC(ctx, id)
		})
	def(b, &mcp.Tool{Name: "salvar_mapa_migracao_gestaoclick", Description: "Vincula cada loja do GestãoClick a uma loja do Nitrous na conexão da migração (substitui o mapa salvo; loja fora do mapa não é migrada). Os ids das lojas do GestãoClick são retornados por status_migracao_gestaoclick_api.", Annotations: escrita},
		func(ctx context.Context, in MapaLojasMigracaoIn) (migracao.ConexaoGC, error) {
			mapa := map[string]uuid.UUID{}
			for _, k := range slices.Sorted(maps.Keys(in.MapaLojas)) { // ordem fixa: o erro é sempre o da menor loja (ROB-80)
				//uid:ok erro por campo (mapa_lojas) com texto próprio «Use o id (uuid) da loja do Nitrous.»
				id, err := uuid.Parse(in.MapaLojas[k])
				if err != nil {
					return migracao.ConexaoGC{}, apperr.Invalid(map[string]string{"mapa_lojas": "Use o id (uuid) da loja do Nitrous."})
				}
				mapa[k] = id
			}
			return d.Migracao.SalvarMapaLojasGC(ctx, migracao.MapaLojasInput{MapaLojas: mapa})
		})
	def(b, &mcp.Tool{Name: "testar_conexao_migracao_gestaoclick", Description: "Testa a conexão com a API do GestãoClick com os tokens já salvos e retorna as lojas que eles acessam (os tokens nunca são exibidos). Faz uma chamada ao GestãoClick (consome a cota de requisições do provedor) e atualiza o resultado do último teste.", Annotations: escrita},
		func(ctx context.Context, _ struct{}) (migracao.ConexaoGC, error) {
			return d.Migracao.TestarConexaoGC(ctx)
		})
	def(b, &mcp.Tool{Name: "listar_lotes_migracao", Description: "Os últimos lotes de migração por planilha (pessoas, itens, saldos e contas) enviados pela tela, com situação, linhas criadas, atualizadas e com erro. A planilha só pode ser enviada pela tela.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (ItensOut[migracao.LoteMigracao], error) {
			l, err := d.Migracao.Listar(ctx)
			return ItensOut[migracao.LoteMigracao]{Itens: l}, err
		})
	def(b, &mcp.Tool{Name: "ver_lote_migracao", Description: "Um lote de migração por planilha: colunas, mapeamento, amostra, parâmetros, contagens e os primeiros erros.", Annotations: ro},
		func(ctx context.Context, in IDIn) (migracao.LoteMigracao, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return migracao.LoteMigracao{}, err
			}
			return d.Migracao.Obter(ctx, id)
		})
	def(b, &mcp.Tool{Name: "relatorio_lote_migracao", Description: "O relatório de erros de um lote de migração por planilha, em CSV (linha, coluna, campo, identificação e motivo). O CSV pode trazer a identificação (nome, código) das linhas que falharam, como na rota HTTP, atrás de migracao.executar.", Annotations: ro},
		func(ctx context.Context, in IDIn) (RelatorioCSVOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return RelatorioCSVOut{}, err
			}
			conteudo, nome, err := d.Migracao.Relatorio(ctx, id)
			return RelatorioCSVOut{Arquivo: nome, Conteudo: string(conteudo)}, err
		})
}
