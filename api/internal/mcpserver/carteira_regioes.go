package mcpserver

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// CRM-G02: carteira e territórios. As ferramentas chamam o mesmo service das rotas /carteira/…: mesmas permissões e regras.
// «transferir_carteira» sempre espera uma pessoa (move clientes, oportunidades e meta); as regiões seguem a classe «cadastros».

type RegioesCarteiraIn struct {
	Busca  string `json:"busca,omitempty" jsonschema:"parte do nome, da cidade ou do bairro da região"`
	Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type RegioesCarteiraOut struct {
	Total int                        `json:"total"`
	Itens []cadastros.RegiaoCarteira `json:"itens"`
}

type SalvarRegiaoCarteiraIn struct {
	ID           string `json:"id,omitempty" jsonschema:"id (uuid) da região para alterar; vazio cria uma nova"`
	Nome         string `json:"nome" jsonschema:"nome da região (único na empresa)"`
	Tipo         string `json:"tipo" jsonschema:"cidade (cidade + uf), bairro (bairro + cidade + uf) ou cep (faixa de CEP). Vale a região mais específica: bairro, depois faixa de CEP, depois cidade"`
	UF           string `json:"uf,omitempty" jsonschema:"sigla do estado (tipos cidade e bairro)"`
	Cidade       string `json:"cidade,omitempty" jsonschema:"cidade (tipos cidade e bairro)"`
	Bairro       string `json:"bairro,omitempty" jsonschema:"bairro (tipo bairro)"`
	CEPInicio    string `json:"cep_inicio,omitempty" jsonschema:"primeiro CEP da faixa, 8 dígitos, com ou sem hífen (tipo cep)"`
	CEPFim       string `json:"cep_fim,omitempty" jsonschema:"último CEP da faixa, 8 dígitos, com ou sem hífen (tipo cep)"`
	VendedorID   string `json:"vendedor_id" jsonschema:"id (uuid) do funcionário que recebe os clientes novos da região"`
	SupervisorID string `json:"supervisor_id,omitempty" jsonschema:"id (uuid) do funcionário supervisor da região"`
	Ordem        int    `json:"ordem,omitempty" jsonschema:"desempate entre regiões do mesmo tipo que cobrem o mesmo endereço: a menor vale primeiro"`
	Ativa        *bool  `json:"ativa,omitempty" jsonschema:"false: a região não recebe cliente novo (padrão: ativa)"`
}

type ExcluirRegiaoCarteiraIn struct {
	ID string `json:"id" jsonschema:"id (uuid) da região; os clientes já atribuídos por ela continuam com o vendedor"`
}

type ExcluirRegiaoCarteiraOut struct {
	Excluida bool `json:"excluida"`
}

type PreviaTransferenciaCarteiraIn struct {
	DeVendedorID     string   `json:"de_vendedor_id,omitempty" jsonschema:"id (uuid) do vendedor que cede a carteira; vazio e sem cliente_ids: os clientes que estão sem vendedor"`
	ParaVendedorID   string   `json:"para_vendedor_id" jsonschema:"id (uuid) do vendedor que recebe a carteira"`
	RegiaoID         string   `json:"regiao_id,omitempty" jsonschema:"id (uuid) da região: apenas os clientes cujo endereço pertence a ela"`
	UF               string   `json:"uf,omitempty" jsonschema:"apenas os clientes do estado (sigla)"`
	Cidade           string   `json:"cidade,omitempty" jsonschema:"apenas os clientes da cidade (sem diferença de acento ou caixa)"`
	Bairro           string   `json:"bairro,omitempty" jsonschema:"apenas os clientes do bairro (sem diferença de acento ou caixa)"`
	ClienteIDs       []string `json:"cliente_ids,omitempty" maxItems:"1000" jsonschema:"ids (uuid) de clientes escolhidos, no máximo 200 por chamada"`
	SemOportunidades bool     `json:"sem_oportunidades,omitempty" jsonschema:"true: as oportunidades abertas NÃO passam junto (padrão: passam)"`
	SemMeta          bool     `json:"sem_meta,omitempty" jsonschema:"true: a parte da meta de valor do mês NÃO passa junto (padrão: passa)"`
}

type TransferirCarteiraMCPIn struct {
	DeVendedorID     string   `json:"de_vendedor_id,omitempty" jsonschema:"id (uuid) do vendedor que cede a carteira; vazio e sem cliente_ids: os clientes que estão sem vendedor"`
	ParaVendedorID   string   `json:"para_vendedor_id" jsonschema:"id (uuid) do vendedor que recebe a carteira"`
	RegiaoID         string   `json:"regiao_id,omitempty" jsonschema:"id (uuid) da região: apenas os clientes cujo endereço pertence a ela"`
	UF               string   `json:"uf,omitempty" jsonschema:"apenas os clientes do estado (sigla)"`
	Cidade           string   `json:"cidade,omitempty" jsonschema:"apenas os clientes da cidade (sem diferença de acento ou caixa)"`
	Bairro           string   `json:"bairro,omitempty" jsonschema:"apenas os clientes do bairro (sem diferença de acento ou caixa)"`
	ClienteIDs       []string `json:"cliente_ids,omitempty" maxItems:"1000" jsonschema:"ids (uuid) de clientes escolhidos, no máximo 200 por chamada"`
	SemOportunidades bool     `json:"sem_oportunidades,omitempty" jsonschema:"true: as oportunidades abertas NÃO passam junto (padrão: passam)"`
	SemMeta          bool     `json:"sem_meta,omitempty" jsonschema:"true: a parte da meta de valor do mês NÃO passa junto (padrão: passa)"`
	Motivo           string   `json:"motivo,omitempty" jsonschema:"motivo da transferência da carteira (registrado no histórico)"`
	Chave            string   `json:"chave,omitempty" jsonschema:"chave de idempotência: repetir a mesma chave devolve a transferência que já foi feita, sem mover nada novamente"`
}

type HistoricoCarteiraIn struct {
	LoteID string `json:"lote_id,omitempty" jsonschema:"id (uuid) de uma transferência: lista os clientes movidos por ela; vazio lista as transferências"`
	Pagina int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type HistoricoCarteiraOut struct {
	Total      int                           `json:"total"`
	Lotes      []cadastros.LoteCarteira      `json:"lotes,omitempty"`
	Movimentos []cadastros.MovimentoCarteira `json:"clientes,omitempty"`
}

func (in PreviaTransferenciaCarteiraIn) converter() (cadastros.PreviaTransferenciaIn, error) {
	de, err := uidPonteiro(in.DeVendedorID, "de_vendedor_id")
	if err != nil {
		return cadastros.PreviaTransferenciaIn{}, err
	}
	para, err := uid(in.ParaVendedorID, "para_vendedor_id")
	if err != nil {
		return cadastros.PreviaTransferenciaIn{}, err
	}
	regiao, err := uidPonteiro(in.RegiaoID, "regiao_id")
	if err != nil {
		return cadastros.PreviaTransferenciaIn{}, err
	}
	ids, err := idsDeEmMassa(in.ClienteIDs, 0)
	if err != nil {
		return cadastros.PreviaTransferenciaIn{}, err
	}
	oport, meta := !in.SemOportunidades, !in.SemMeta
	return cadastros.PreviaTransferenciaIn{
		FiltroTransferencia: cadastros.FiltroTransferencia{DeVendedorID: de, RegiaoID: regiao, UF: in.UF, Cidade: in.Cidade, Bairro: in.Bairro, ClienteIDs: ids},
		ParaVendedorID:      para, LevarOportunidades: &oport, LevarMeta: &meta}, nil
}

func (in TransferirCarteiraMCPIn) converter() (cadastros.TransferirCarteiraIn, error) {
	p, err := PreviaTransferenciaCarteiraIn{DeVendedorID: in.DeVendedorID, ParaVendedorID: in.ParaVendedorID, RegiaoID: in.RegiaoID, UF: in.UF, Cidade: in.Cidade, Bairro: in.Bairro,
		ClienteIDs: in.ClienteIDs, SemOportunidades: in.SemOportunidades, SemMeta: in.SemMeta}.converter()
	if err != nil {
		return cadastros.TransferirCarteiraIn{}, err
	}
	return cadastros.TransferirCarteiraIn{PreviaTransferenciaIn: p, Motivo: in.Motivo, Chave: in.Chave}, nil
}

func (in SalvarRegiaoCarteiraIn) converter() (uuid.UUID, cadastros.RegiaoCarteiraEntrada, error) {
	var id uuid.UUID
	if in.ID != "" {
		var err error
		if id, err = uidDeRegistro(in.ID); err != nil { // o id zerado também é recusado (ROB-144)
			return uuid.Nil, cadastros.RegiaoCarteiraEntrada{}, err
		}
	}
	vend, err := uid(in.VendedorID, "vendedor_id")
	if err != nil {
		return uuid.Nil, cadastros.RegiaoCarteiraEntrada{}, err
	}
	sup, err := uidPonteiro(in.SupervisorID, "supervisor_id")
	if err != nil {
		return uuid.Nil, cadastros.RegiaoCarteiraEntrada{}, err
	}
	return id, cadastros.RegiaoCarteiraEntrada{Nome: in.Nome, Tipo: in.Tipo, UF: in.UF, Cidade: in.Cidade, Bairro: in.Bairro, CEPInicio: in.CEPInicio, CEPFim: in.CEPFim,
		VendedorID: vend, SupervisorID: sup, Ordem: in.Ordem, Ativa: in.Ativa}, nil
}

func init() {
	catalogoEscritas["salvar_regiao_carteira"] = aprovacaomcp.Escrita{Nome: "salvar_regiao_carteira", Classe: "cadastros", Risco: aprovacaomcp.RiscoBaixo,
		Titulo: "Criar ou alterar uma região da carteira (cidade, bairro ou faixa de CEP, com o vendedor dela)"}
	catalogoEscritas["excluir_regiao_carteira"] = aprovacaomcp.Escrita{Nome: "excluir_regiao_carteira", Classe: "cadastros", Risco: aprovacaomcp.RiscoMedio,
		Titulo: "Excluir uma região da carteira (os clientes já atribuídos continuam com o vendedor)"}
	catalogoEscritas["transferir_carteira"] = aprovacaomcp.Escrita{Nome: "transferir_carteira", Classe: "cadastros", Risco: aprovacaomcp.RiscoMedio,
		Titulo: "Transferir a carteira de um vendedor para outro (leva as oportunidades abertas e a parte da meta do mês)", ExigeAprovacao: true}
	exigePermissaoParaPedir(cadastros.PermCarteiraEditar, "salvar_regiao_carteira", "excluir_regiao_carteira")
	exigePermissaoParaPedir(cadastros.PermCarteiraTransferir, "transferir_carteira")
	validacaoExtra["transferir_carteira"] = func(raw json.RawMessage) error {
		var in TransferirCarteiraMCPIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		_, err := in.converter()
		return err
	}
	validacaoExtra["salvar_regiao_carteira"] = func(raw json.RawMessage) error {
		var in SalvarRegiaoCarteiraIn
		if err := json.Unmarshal(raw, &in); err != nil {
			return err
		}
		_, _, err := in.converter()
		return err
	}
}

func addCarteiraRegioes(b *builder, d Deps) {
	b.em(acesso.IACRM)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_regioes_carteira", Description: "Lista as regiões da carteira (CRM-G02): cada região é uma cidade, um bairro ou uma faixa de CEP vinculada a um vendedor (e a um supervisor). O cliente novo sem vendedor recebe o da região mais específica que cobre o endereço dele (bairro, depois faixa de CEP, depois cidade).", Annotations: ro},
		func(ctx context.Context, in RegioesCarteiraIn) (RegioesCarteiraOut, error) {
			itens, total, err := d.Cadastros.ListarRegioes(ctx, cadastros.FiltroRegioes{Q: in.Busca, Page: in.Pagina, PerPage: 50})
			return RegioesCarteiraOut{Total: total, Itens: itens}, err
		})
	def(b, &mcp.Tool{Name: "salvar_regiao_carteira", Description: "Cria (sem id) ou altera (com id) uma região da carteira: tipo cidade, bairro ou cep, o vendedor que recebe os clientes novos dela e, se quiser, o supervisor. Requer escopo mcp:write e a permissão cadastros.carteira.editar.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in SalvarRegiaoCarteiraIn) (cadastros.RegiaoCarteira, error) {
			id, entrada, err := in.converter()
			if err != nil {
				return cadastros.RegiaoCarteira{}, err
			}
			return d.Cadastros.SalvarRegiao(ctx, id, entrada)
		})
	def(b, &mcp.Tool{Name: "excluir_regiao_carteira", Description: "Exclui uma região da carteira. Os clientes que ela já atribuiu continuam com o vendedor; apenas deixa de se aplicar a clientes novos. Requer escopo mcp:write e a permissão cadastros.carteira.editar.", Annotations: destrutiva},
		func(ctx context.Context, in ExcluirRegiaoCarteiraIn) (ExcluirRegiaoCarteiraOut, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return ExcluirRegiaoCarteiraOut{}, err
			}
			if err := d.Cadastros.ExcluirRegiao(ctx, id); err != nil {
				return ExcluirRegiaoCarteiraOut{}, err
			}
			return ExcluirRegiaoCarteiraOut{Excluida: true}, nil
		})
	def(b, &mcp.Tool{Name: "previa_transferencia_carteira", Description: "Prévia de «Transferir carteira»: quantidade de clientes que mudariam de vendedor, de oportunidades abertas transferidas e valor da meta do mês transferido, sem salvar nada. A comissão dos pedidos já feitos nunca muda: permanece com o vendedor original. Requer a permissão cadastros.carteira.transferir.", Annotations: ro},
		func(ctx context.Context, in PreviaTransferenciaCarteiraIn) (cadastros.PreviaTransferencia, error) {
			entrada, err := in.converter()
			if err != nil {
				return cadastros.PreviaTransferencia{}, err
			}
			return d.Cadastros.PreviaTransferencia(ctx, entrada)
		})
	def(b, &mcp.Tool{Name: "transferir_carteira", Description: "Transfere a carteira de um vendedor para outro (CRM-G02): altera o vendedor dos clientes do filtro (região, UF, cidade, bairro ou ids) e transfere também as oportunidades abertas e a parte da meta de valor do mês; a comissão dos pedidos já feitos permanece com o vendedor original. Sem de_vendedor_id e sem cliente_ids, transfere os clientes sem vendedor. Use previa_transferencia_carteira antes. Repetir a mesma chave não transfere nada novamente. Requer escopo mcp:write; o pedido sempre aguarda a aprovação de uma pessoa (veja consultar_pedido_aprovacao).", Annotations: destrutiva},
		func(ctx context.Context, in TransferirCarteiraMCPIn) (cadastros.LoteCarteira, error) {
			entrada, err := in.converter()
			if err != nil {
				return cadastros.LoteCarteira{}, err
			}
			return d.Cadastros.TransferirCarteira(ctx, entrada)
		})
	conferirAntesDoPedido(b, "transferir_carteira", func(ctx context.Context, in TransferirCarteiraMCPIn) error { // MCP-71: recusa antes de pedir a aprovação
		entrada, err := in.converter()
		if err != nil {
			return err
		}
		p, err := d.Cadastros.PreviaTransferencia(ctx, entrada.PreviaTransferenciaIn)
		if err != nil {
			return err
		}
		if p.Clientes == 0 {
			return apperr.InvalidMsg("Nenhum cliente corresponde a este filtro (ou já é do vendedor que recebe).")
		}
		return nil
	})
	def(b, &mcp.Tool{Name: "historico_carteira", Description: "Histórico das transferências de carteira: sem lote_id, as transferências (de quem para quem, quantos clientes, oportunidades e quanto da meta, responsável e data); com lote_id, os clientes movidos por aquela transferência.", Annotations: ro},
		func(ctx context.Context, in HistoricoCarteiraIn) (HistoricoCarteiraOut, error) {
			f := cadastros.FiltroLotes{Page: in.Pagina, PerPage: 50}
			if in.LoteID == "" {
				lotes, total, err := d.Cadastros.ListarLotes(ctx, f)
				return HistoricoCarteiraOut{Total: total, Lotes: lotes}, err
			}
			lote, err := uid(in.LoteID, "lote_id")
			if err != nil {
				return HistoricoCarteiraOut{}, err
			}
			mov, total, err := d.Cadastros.MovimentosDoLote(ctx, lote, f)
			return HistoricoCarteiraOut{Total: total, Movimentos: mov}, err
		})
}
