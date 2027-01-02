package vendas

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// MOD-01: modelos de orçamento e de venda. O modelo guarda itens (quantidade e desconto, sem preço) e observações; o preço
// vem da tabela da loja na hora de montar. O backend NÃO cria o pedido: devolve as linhas resolvidas e quem chama grava
// pelo mesmo serviço de sempre (Criar), então nenhuma regra do pedido muda.

type ModeloPedidoItemInput struct {
	ItemID       uuid.UUID `json:"item_id" doc:"Produto (ou a variação) ou serviço" jsonschema:"id do produto (ou da variação escolhida) ou serviço"`
	Quantidade   string    `json:"quantidade" doc:"Maior que zero" jsonschema:"quantidade, maior que zero"`
	Desconto     string    `json:"desconto,omitempty" required:"false" jsonschema:"desconto da linha (valor em reais ou percentual, conforme desconto_tipo); vazio: sem desconto"`
	DescontoTipo string    `json:"desconto_tipo,omitempty" required:"false" enum:"valor,percentual," doc:"Padrão: percentual" jsonschema:"valor ou percentual (padrão: percentual)"`
	Detalhes     string    `json:"detalhes,omitempty" required:"false" maxLength:"500" jsonschema:"texto livre da linha (até 500 caracteres)"`
}

type ModeloPedidoInput struct {
	edicao.Precondicao
	Etapa               string                  `json:"etapa" enum:"orcamento,venda" doc:"Modelo de orçamento ou de venda; não pode ser alterado após a criação" jsonschema:"orcamento ou venda; não pode ser alterado após a criação"`
	Nome                string                  `json:"nome" minLength:"1" maxLength:"80" doc:"Único por etapa" jsonschema:"nome do modelo (até 80 caracteres), único por etapa"`
	LojaID              *uuid.UUID              `json:"loja_id,omitempty" required:"false" doc:"Vazio: vale em todas as lojas da empresa" jsonschema:"id da loja a que o modelo se restringe; vazio: todas as lojas"`
	Observacoes         string                  `json:"observacoes,omitempty" required:"false" maxLength:"5000" doc:"Observações que aparecem para o cliente" jsonschema:"observações que aparecem para o cliente (até 5000 caracteres)"`
	ObservacoesInternas string                  `json:"observacoes_internas,omitempty" required:"false" maxLength:"5000" jsonschema:"observações internas, só da equipe (até 5000 caracteres)"`
	Itens               []ModeloPedidoItemInput `json:"itens" minItems:"1" maxItems:"200" jsonschema:"linhas do modelo (de 1 a 200): produto ou serviço, quantidade e desconto; sem preço, o preço é obtido da tabela no momento"`
}

type ModeloPedidoItem struct {
	ItemID       uuid.UUID  `json:"item_id"`
	Nome         string     `json:"nome"`
	Codigo       string     `json:"codigo"`
	FotoID       *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto"`
	Tipo         string     `json:"tipo" enum:"produto,servico"`
	Quantidade   string     `json:"quantidade"`
	Desconto     string     `json:"desconto"`
	DescontoTipo string     `json:"desconto_tipo" enum:"valor,percentual"`
	Detalhes     string     `json:"detalhes"`
	Situacao     string     `json:"situacao" enum:"ok,inativo,removido" doc:"inativo e removido não são incluídos no pedido montado e geram aviso"`
}

type ModeloPedido struct {
	ID                  uuid.UUID          `json:"id"`
	Etapa               string             `json:"etapa" enum:"orcamento,venda"`
	Nome                string             `json:"nome"`
	LojaID              *uuid.UUID         `json:"loja_id"`
	Observacoes         string             `json:"observacoes"`
	ObservacoesInternas string             `json:"observacoes_internas"`
	Itens               []ModeloPedidoItem `json:"itens"`
	AtualizadoEm        time.Time          `json:"atualizado_em" readOnly:"true"`
}

// LinhaDeModelo é uma linha do pedido já resolvida (preço atual da tabela, saldo e aviso do item), no formato de PedidoItemInput.
type LinhaDeModelo struct {
	ItemID       uuid.UUID       `json:"item_id"`
	Nome         string          `json:"nome"`
	Codigo       string          `json:"codigo"`
	Tipo         string          `json:"tipo" enum:"produto,servico"`
	Quantidade   string          `json:"quantidade"`
	TabelaID     *uuid.UUID      `json:"tabela_id" doc:"Tabela de onde veio o preço"`
	ValorUnit    string          `json:"valor_unit" doc:"Preço atual na tabela da loja (nunca o de quando o modelo foi salvo)"`
	Desconto     string          `json:"desconto"`
	DescontoTipo string          `json:"desconto_tipo" enum:"valor,percentual"`
	Detalhes     string          `json:"detalhes"`
	Estoque      string          `json:"estoque" doc:"Saldo na loja atual"`
	AvisoVenda   string          `json:"aviso_venda" doc:"Aviso do cadastro do item (OE-05)"`
	Pedido       PedidoItemInput `json:"item_pedido" jsonschema:"a linha pronta para o campo itens de criar_orcamento ou criar_venda: copie este objeto sem alterações (sem valor_unit, o preço é obtido da tabela ao salvar)"`
}

type PedidoDeModelo struct {
	ModeloID            uuid.UUID       `json:"modelo_id"`
	Etapa               string          `json:"etapa" enum:"orcamento,venda"`
	Nome                string          `json:"nome"`
	Observacoes         string          `json:"observacoes"`
	ObservacoesInternas string          `json:"observacoes_internas"`
	Linhas              []LinhaDeModelo `json:"linhas" doc:"Prontas para o campo itens de criar_orcamento ou criar_venda"`
	Avisos              []string        `json:"avisos" doc:"Itens do modelo não incluídos (inativos ou removidos)"`
}

func lerModelos(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]ModeloPedido, error) {
	// x:ok sql: where é literal passado pelos chamadores do pacote; valores em $n
	rows, err := tx.Query(ctx, `SELECT m.id, m.etapa, m.nome, m.loja_id, m.observacoes, m.observacoes_internas, m.updated_at
		FROM modelos_pedido m WHERE m.deleted_at IS NULL `+where+` ORDER BY m.etapa, lower(m.nome)`, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ModeloPedido, error) {
		var m ModeloPedido
		err := r.Scan(&m.ID, &m.Etapa, &m.Nome, &m.LojaID, &m.Observacoes, &m.ObservacoesInternas, &m.AtualizadoEm)
		m.Itens = []ModeloPedidoItem{}
		return m, err
	})
	if err != nil || len(out) == 0 {
		return []ModeloPedido{}, err
	}
	ids := make([]uuid.UUID, len(out))
	pos := map[uuid.UUID]int{}
	for i, m := range out {
		ids[i], pos[m.ID] = m.ID, i
	}
	ir, err := tx.Query(ctx, `SELECT p.modelo_id, p.item_id, i.nome, i.codigo, `+anexo.FotoItem("i.id", "i.pai_id")+`, i.tipo, p.quantidade, p.desconto, p.desconto_tipo, p.detalhes,
			CASE WHEN i.deleted_at IS NOT NULL THEN 'removido' WHEN NOT i.ativo THEN 'inativo' ELSE 'ok' END
		FROM modelo_pedido_itens p JOIN itens i ON i.id = p.item_id WHERE p.modelo_id = ANY($1) ORDER BY p.modelo_id, p.ordem`, ids)
	if err != nil {
		return nil, err
	}
	defer ir.Close()
	for ir.Next() {
		var mid uuid.UUID
		var it ModeloPedidoItem
		var qtd, desc decimal.Decimal
		if err := ir.Scan(&mid, &it.ItemID, &it.Nome, &it.Codigo, &it.FotoID, &it.Tipo, &qtd, &desc, &it.DescontoTipo, &it.Detalhes, &it.Situacao); err != nil {
			return nil, err
		}
		it.Quantidade, it.Desconto = num.TextoComCasas(qtd, 3), dinheiro(desc)
		out[pos[mid]].Itens = append(out[pos[mid]].Itens, it)
	}
	return out, ir.Err()
}

// ListarModelos devolve os modelos que a loja atual pode usar (os da empresa toda e os da loja). Com todas, a tela de
// cadastro vê também os de outras lojas.
func (s *Service) ListarModelos(ctx context.Context, etapa string, todas bool) ([]ModeloPedido, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	if todas {
		if err := perms.Require(ctx, "vendas.auxiliares.ver"); err != nil {
			return nil, err
		}
	}
	if etapa != "" {
		if err := etapaValida(etapa); err != nil {
			return nil, err
		}
	}
	var out []ModeloPedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if todas {
			lojas, restrito, err := perms.Restrito(ctx, tx)
			if err != nil {
				return err
			}
			out, err = lerModelos(ctx, tx, `AND ($1 = '' OR m.etapa = $1) AND (m.loja_id IS NULL OR NOT $2::boolean OR m.loja_id = ANY($3))`, etapa, restrito, lojas)
			return err
		}
		var err error
		out, err = lerModelos(ctx, tx, `AND ($1 = '' OR m.etapa = $1) AND (m.loja_id IS NULL OR m.loja_id = $2)`, etapa, authctx.Atual(ctx).LojaID)
		return err
	})
	return out, err
}

// exigirDonoDoModelo confere quem altera ou exclui: o modelo da empresa toda passa; o de uma loja pede o cadastro inteiro (todas=true) com
// acesso a ela, ou ser a loja atual.
func exigirDonoDoModelo(ctx context.Context, tx pgx.Tx, loja *uuid.UUID, todas bool) error {
	switch {
	case loja == nil:
		return nil
	case todas:
		return perms.RequireLoja(ctx, tx, *loja)
	case *loja != authctx.Atual(ctx).LojaID:
		return apperr.NotFound("Modelo de pedido")
	}
	return nil
}

func obterModelo(ctx context.Context, tx pgx.Tx, id uuid.UUID, qualquerLoja bool) (ModeloPedido, error) {
	l, err := lerModelos(ctx, tx, `AND m.id = $1 AND ($2 OR m.loja_id IS NULL OR m.loja_id = $3)`, id, qualquerLoja, authctx.Atual(ctx).LojaID)
	if err != nil {
		return ModeloPedido{}, err
	}
	if len(l) == 0 {
		return ModeloPedido{}, apperr.NotFound("Modelo de pedido")
	}
	if qualquerLoja {
		if err := perms.RequireLojaOpcional(ctx, tx, l[0].LojaID); err != nil {
			return ModeloPedido{}, err
		}
	}
	return l[0], nil
}

func (s *Service) ObterModelo(ctx context.Context, id uuid.UUID) (ModeloPedido, error) {
	if err := podeVerAux(ctx); err != nil {
		return ModeloPedido{}, err
	}
	var out ModeloPedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = obterModelo(ctx, tx, id, perms.Has(ctx, "vendas.auxiliares.ver"))
		return err
	})
	return out, err
}

func (s *Service) SalvarModelo(ctx context.Context, id uuid.UUID, in ModeloPedidoInput) (ModeloPedido, error) {
	etapa := in.Etapa
	acao := "criar"
	if id != uuid.Nil {
		acao = "editar"
	}
	if err := perms.Require(ctx, "vendas.modelos."+acao+"|vendas.auxiliares."+acao); err != nil {
		return ModeloPedido{}, err
	}
	if err := etapaValida(etapa); err != nil {
		return ModeloPedido{}, err
	}
	in.Nome = strings.TrimSpace(in.Nome)
	f := apperr.Fields{}
	if in.Nome == "" {
		f.Add("nome", "Informe o nome.")
	}
	var out ModeloPedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		precisao, err := num.LerPrecisao(ctx, tx)
		if err != nil {
			return err
		}
		itens := make([]uuid.UUID, 0, len(in.Itens))
		for _, it := range in.Itens {
			itens = append(itens, it.ItemID)
		}
		if err := confere(ctx, tx, f, "itens", "itens", itens...); err != nil {
			return err
		}
		if in.LojaID != nil {
			if err := confere(ctx, tx, f, "loja_id", "lojas", *in.LojaID); err != nil {
				return err
			}
			if f["loja_id"] == "" {
				if err := perms.RequireLoja(ctx, tx, *in.LojaID); err != nil {
					return err
				}
			}
		}
		cem := decimal.NewFromInt(100)
		type valores struct{ qtd, desc decimal.Decimal }
		ls := make([]valores, len(in.Itens))
		for i, it := range in.Itens {
			campo := fmt.Sprintf("itens.%d.", i)
			ls[i].qtd = precisao.QuantidadePositiva(f, campo+"quantidade", it.Quantidade)
			if strings.TrimSpace(it.Desconto) != "" {
				ls[i].desc = num.Dec(f, campo+"desconto", it.Desconto)
			}
			if ls[i].desc.IsNegative() {
				f.Add(campo+"desconto", "O desconto não pode ser negativo.")
			}
			if (it.DescontoTipo == "" || it.DescontoTipo == "percentual") && ls[i].desc.GreaterThan(cem) {
				f.Add(campo+"desconto", "O desconto não pode passar de 100%.")
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		if err := edicao.TravarColecao(ctx, tx, "modelos_pedido"); err != nil {
			return err
		}
		evento := "atualizado"
		if id == uuid.Nil {
			id, evento = uuid.Must(uuid.NewV7()), "criado"
			if _, err := tx.Exec(ctx, `INSERT INTO modelos_pedido (id, tenant_id, etapa, nome, loja_id, observacoes, observacoes_internas, created_by)
				VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7)`,
				id, etapa, in.Nome, in.LojaID, in.Observacoes, in.ObservacoesInternas, authctx.Atual(ctx).AtorID()); err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe um modelo com este nome.")
			}
		} else {
			// a loja atual só mexe nos modelos da empresa toda e nos da própria loja (quem vê o cadastro inteiro, nos das lojas a que tem acesso)
			todas := perms.Require(ctx, "vendas.auxiliares.ver") == nil
			var lojaAtual *uuid.UUID
			var atual time.Time
			err := tx.QueryRow(ctx, `SELECT loja_id, updated_at FROM modelos_pedido WHERE id = $1 AND etapa = $2 AND deleted_at IS NULL FOR UPDATE`, id, etapa).Scan(&lojaAtual, &atual)
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Modelo de pedido")
			}
			if err != nil {
				return err
			}
			if err := exigirDonoDoModelo(ctx, tx, lojaAtual, todas); err != nil {
				return err
			}
			if err := edicao.Conferir(in.Versao, atual); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `UPDATE modelos_pedido SET nome=$3, loja_id=$4, observacoes=$5, observacoes_internas=$6
				WHERE id=$1 AND etapa=$2 AND deleted_at IS NULL`,
				id, etapa, in.Nome, in.LojaID, in.Observacoes, in.ObservacoesInternas)
			if err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe um modelo com este nome.")
			}
			if tag.RowsAffected() == 0 {
				return apperr.NotFound("Modelo de pedido")
			}
			if _, err := tx.Exec(ctx, `DELETE FROM modelo_pedido_itens WHERE modelo_id = $1`, id); err != nil {
				return err
			}
		}
		for i, it := range in.Itens {
			tipo := it.DescontoTipo
			if tipo == "" {
				tipo = "percentual"
			}
			if _, err := tx.Exec(ctx, `INSERT INTO modelo_pedido_itens (tenant_id, modelo_id, ordem, item_id, detalhes, quantidade, desconto, desconto_tipo)
				VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, $7)`, id, i+1, it.ItemID, strings.TrimSpace(it.Detalhes), ls[i].qtd, ls[i].desc, tipo); err != nil {
				return err
			}
		}
		if out, err = obterModelo(ctx, tx, id, true); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "modelo_pedido", id, evento, map[string]any{"nome": in.Nome, "etapa": etapa, "itens": len(in.Itens)})
	})
	return out, err
}

func (s *Service) ExcluirModelo(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "vendas.modelos.excluir|vendas.auxiliares.excluir"); err != nil {
		return err
	}
	todas := perms.Require(ctx, "vendas.auxiliares.ver") == nil
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var lojaAtual *uuid.UUID
		var nome string
		err := tx.QueryRow(ctx, `SELECT loja_id, nome FROM modelos_pedido WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&lojaAtual, &nome)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Modelo de pedido")
		}
		if err != nil {
			return err
		}
		if err := exigirDonoDoModelo(ctx, tx, lojaAtual, todas); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE modelos_pedido SET deleted_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "modelo_pedido", id, "excluido", map[string]any{"nome": nome})
	})
}

// MontarPedidoDeModelo resolve as linhas do modelo com o mesmo resolvedor da linha de venda (ItemParaVenda: preço da tabela
// padrão da loja, saldo e aviso do item), então o preço montado é o que Criar usa. Não grava nada.
func (s *Service) MontarPedidoDeModelo(ctx context.Context, id uuid.UUID) (PedidoDeModelo, error) {
	var m ModeloPedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		m, err = obterModelo(ctx, tx, id, false)
		return err
	})
	if err != nil {
		return PedidoDeModelo{}, err
	}
	if err := perms.Require(ctx, perm(m.Etapa, "ver")); err != nil { // só lê: quem grava o pedido é o Criar, com a permissão de criar
		return PedidoDeModelo{}, err
	}
	out := PedidoDeModelo{ModeloID: m.ID, Etapa: m.Etapa, Nome: m.Nome, Observacoes: m.Observacoes, ObservacoesInternas: m.ObservacoesInternas, Linhas: []LinhaDeModelo{}, Avisos: []string{}}
	for _, it := range m.Itens {
		if it.Situacao != "ok" {
			out.Avisos = append(out.Avisos, it.Nome+" está "+map[string]string{"inativo": "inativo", "removido": "removido do cadastro"}[it.Situacao]+" e não foi incluído.")
			continue
		}
		info, err := s.ItemParaVenda(ctx, it.ItemID, uuid.Nil)
		if err != nil {
			return PedidoDeModelo{}, err
		}
		l := LinhaDeModelo{ItemID: it.ItemID, Nome: it.Nome, Codigo: it.Codigo, Tipo: it.Tipo, Quantidade: it.Quantidade, Desconto: it.Desconto, DescontoTipo: it.DescontoTipo,
			Detalhes: it.Detalhes, Estoque: info.Estoque, AvisoVenda: info.AvisoVenda, ValorUnit: "0.00"}
		padrao := -1 // a tabela padrão da loja, ou a primeira: a mesma escolha da linha do formulário
		for i, p := range info.Precos {
			if padrao < 0 || p.Padrao && !info.Precos[padrao].Padrao {
				padrao = i
			}
		}
		if padrao >= 0 {
			tab := info.Precos[padrao].TabelaID
			l.TabelaID, l.ValorUnit = &tab, info.Precos[padrao].Valor
		}
		l.Pedido = PedidoItemInput{ItemID: it.ItemID, Quantidade: it.Quantidade, TabelaID: l.TabelaID, Desconto: it.Desconto, DescontoTipo: it.DescontoTipo, Detalhes: it.Detalhes}
		out.Linhas = append(out.Linhas, l)
	}
	if err := s.aplicarRegrasAoModelo(ctx, out.Linhas); err != nil {
		return PedidoDeModelo{}, err
	}
	return out, nil
}

// aplicarRegrasAoModelo põe nas linhas montadas o preço da regra que valer para a quantidade delas (REGRAS-78), num lote só, na
// mesma loja que o ItemParaVenda usou.
func (s *Service) aplicarRegrasAoModelo(ctx context.Context, linhas []LinhaDeModelo) error {
	if len(linhas) == 0 {
		return nil
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		tem, err := itens.TemRegrasPreco(ctx, tx)
		if err != nil || !tem {
			return err
		}
		loja, err := perms.LojaAlvo(ctx, tx, uuid.Nil)
		if err != nil {
			return err
		}
		qs := make([]itens.ConsultaPreco, len(linhas))
		for i, l := range linhas {
			qs[i] = itens.ConsultaPreco{ItemID: l.ItemID, Quantidade: num.DecOuZero(l.Quantidade)}
		}
		rs, err := itens.ResolverPrecosTx(ctx, tx, itens.ContextoPreco{LojaID: &loja}, qs)
		if err != nil {
			return err
		}
		for i, r := range rs {
			if r.RegraID != nil {
				linhas[i].ValorUnit, linhas[i].Pedido.ValorUnit = r.Valor, r.Valor
			}
		}
		return nil
	})
}
