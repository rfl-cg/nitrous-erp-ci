package atendimentoia

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
)

// As ferramentas da IA do atendimento são SÓ de leitura e o escopo é fixado pelo servidor: a empresa vem do ctx (RLS), a loja vem da configuração
// e o cliente vem do telefone desta conversa. Nenhuma ferramenta recebe empresa, loja ou cliente do modelo; por isso nenhum texto de cliente
// consegue ampliar o que ela enxerga. A única «escrita» é encaminhar_atendente, que só marca a conversa para uma pessoa.

// sessao é o estado de uma rodada do modelo numa conversa.
type sessao struct {
	s          *Service
	cfg        ConfigAtendimento
	conversaID uuid.UUID
	contato    string
	empresa    string

	loja      uuid.UUID
	lojaNome  string
	cliente   *uuid.UUID
	clienteNm string
	achou     bool // já resolveu a identidade

	encaminhar string // motivo, quando o modelo chamou encaminhar_atendente
}

// ferramentasDeclaradas é o catálogo comum da IA (PERM-35, §23.8) para as ferramentas do atendimento. O escopo é fixado pelo servidor (empresa,
// loja e o cliente do telefone), então não há permissão de pessoa a exigir: a ação é «*». Quem acrescenta uma ferramenta em ferramentas()
// declara o módulo aqui; TestIAFerramentasDeclaradas reprova a que ficar sem.
var ferramentasDeclaradas = map[string]acesso.ModuloIA{
	"buscar_produtos":      acesso.IAItens,
	"informacoes_loja":     acesso.IASistema,
	"meus_pedidos":         acesso.IAVendas,
	"encaminhar_atendente": acesso.IASistema,
}

func init() {
	for nome, m := range ferramentasDeclaradas {
		acesso.RegistrarIA(acesso.EntradaIA{Tipo: acesso.IATipoAtendimento, Nome: nome, Modulo: m, Acao: acesso.AcaoSemPermissao})
	}
}

func schema(props string, required ...string) json.RawMessage {
	r := "[]"
	if len(required) > 0 {
		b, _ := json.Marshal(required)
		r = string(b)
	}
	return json.RawMessage(`{"type":"object","properties":` + props + `,"required":` + r + `,"additionalProperties":false}`)
}

func (x *sessao) ferramentas() []ai.ToolDef {
	motivos, _ := json.Marshal(MotivosModelo)
	return []ai.ToolDef{
		{Tool: ai.Tool{Name: "buscar_produtos", Description: "Procura produtos à venda pelo nome ou código e informa o preço de hoje e se há no estoque da loja. Devolve no máximo 5.",
			Schema: schema(`{"consulta":{"type":"string","description":"Nome ou código do produto, como o cliente escreveu","maxLength":60}}`, "consulta")}, ReadOnly: true, Run: x.buscarProdutos},
		{Tool: ai.Tool{Name: "informacoes_loja", Description: "Endereço, telefone e horário de funcionamento da loja.", Schema: schema(`{}`)}, ReadOnly: true, Run: x.informacoesLoja},
		{Tool: ai.Tool{Name: "meus_pedidos", Description: "Situação dos pedidos DESTE cliente (o dono do telefone desta conversa). Sem argumento, os 5 mais recentes. Não consulta pedidos de outras pessoas.",
			Schema: schema(`{"numero":{"type":"integer","description":"Número do pedido, se o cliente informou","minimum":1}}`)}, ReadOnly: true, Run: x.meusPedidos},
		{Tool: ai.Tool{Name: "encaminhar_atendente", Description: "Passa a conversa para uma pessoa da equipe. Use quando o cliente pedir uma pessoa, reclamar, negociar, falar de pagamento ou quando você não souber.",
			Schema: schema(`{"motivo":{"type":"string","enum":`+string(motivos)+`}}`, "motivo")}, Run: x.encaminharAtendente},
	}
}

// reais formata o valor que vem do banco como texto («15.60») no padrão do Brasil.
func reais(num string) string {
	d, err := decimal.NewFromString(num)
	if err != nil {
		return "R$ " + num
	}
	return br.Reais(d)
}

// lojaAtual acha a loja da configuração (ou a primeira ativa).
func (x *sessao) lojaAtual(ctx context.Context, tx pgx.Tx) error {
	if x.loja != uuid.Nil {
		return nil
	}
	var err error
	if x.cfg.LojaID != nil {
		err = tx.QueryRow(ctx, `SELECT id, nome FROM lojas WHERE id = $1 AND ativo`, *x.cfg.LojaID).Scan(&x.loja, &x.lojaNome)
		if err == nil {
			return nil
		}
		if err != pgx.ErrNoRows {
			return err
		}
	}
	err = tx.QueryRow(ctx, `SELECT id, nome FROM lojas WHERE ativo ORDER BY created_at, id LIMIT 1`).Scan(&x.loja, &x.lojaNome)
	if err == pgx.ErrNoRows {
		return errors.New("nenhuma loja ativa")
	}
	return err
}

type produto struct {
	Codigo     string `json:"codigo"`
	Nome       string `json:"nome"`
	Preco      string `json:"preco"`
	Disponivel bool   `json:"disponivel"`
	Quantidade string `json:"quantidade_em_estoque,omitempty"`
}

func (x *sessao) buscarProdutos(ctx context.Context, args json.RawMessage) (any, error) {
	var a struct {
		Consulta string `json:"consulta"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, errors.New("argumentos inválidos")
	}
	termos := strings.Fields(br.Normalize(a.Consulta))
	if len(termos) > 5 {
		termos = termos[:5]
	}
	var uteis []string
	for _, t := range termos {
		if len([]rune(t)) >= 2 {
			uteis = append(uteis, t)
		}
	}
	if len(uteis) == 0 {
		return map[string]any{"produtos": []produto{}, "aviso": "Solicite ao cliente o nome do produto."}, nil
	}
	out := []produto{}
	err := x.s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := x.lojaAtual(ctx, tx); err != nil {
			return err
		}
		c := db.NovasCondicoes().ComArgs(x.loja) // $1 = a loja
		for _, t := range uteis {
			c.Add(`coalesce(nullif(i.busca, ''), p.busca) LIKE ?`, db.Contem(t))
		}
		propria, err := itens.TabelaPropriaTx(ctx, tx, x.loja)
		if err != nil {
			return err
		}
		preco, args := itens.PrecoNaLojaSQL(propria, "i.id", "coalesce(pr.valor, i.valor_venda, p.valor_venda)", c.Args)
		// À venda: ativo, vendido separado e com preço. Variação herda o preço e o cadastro do item pai. Só colunas públicas: nada de custo, margem nem fornecedor.
		rows, err := tx.Query(ctx, `SELECT i.codigo, i.nome, coalesce(i.variacao, ''), `+preco+`::text, i.movimenta_estoque, coalesce(il.atual, 0)::text
			FROM itens i LEFT JOIN itens p ON p.id = i.pai_id LEFT JOIN item_lojas il ON il.item_id = i.id AND il.loja_id = $1
			LEFT JOIN LATERAL (SELECT p2.valor FROM item_precos p2 JOIN tabelas_preco t ON t.id = p2.tabela_id WHERE p2.item_id = i.id AND t.ativo
			    AND (NOT EXISTS (SELECT 1 FROM tabela_preco_lojas x WHERE x.tabela_id = t.id) OR EXISTS (SELECT 1 FROM tabela_preco_lojas x WHERE x.tabela_id = t.id AND x.loja_id = $1))
			    ORDER BY t.padrao DESC, t.nome LIMIT 1) pr ON true
			WHERE i.deleted_at IS NULL AND i.ativo AND i.vendido_separado AND NOT i.possui_variacoes
			  AND (p.id IS NULL OR (p.deleted_at IS NULL AND p.ativo))
			  AND `+preco+` > 0
			  AND `+strings.Join(c.Onde, " AND ")+`
			ORDER BY i.nome, i.variacao NULLS FIRST LIMIT 5`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var codigo, nome, variacao, preco, atual string
			var controla bool
			if err := rows.Scan(&codigo, &nome, &variacao, &preco, &controla, &atual); err != nil {
				return err
			}
			if variacao != "" {
				nome += " · " + variacao
			}
			pr := produto{Codigo: codigo, Nome: nome, Preco: reais(preco), Disponivel: true}
			if controla {
				q := num.DecOuZero(atual)
				pr.Disponivel = q.IsPositive()
				switch {
				case !q.IsPositive():
				case q.GreaterThan(decimal.NewFromInt(50)):
					pr.Quantidade = "mais de 50"
				default:
					pr.Quantidade = q.String()
				}
			}
			out = append(out, pr)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, errors.New("não foi possível consultar agora")
	}
	res := map[string]any{"loja": x.lojaNome, "produtos": out, "observacao": "Preço de tabela de hoje; o estoque muda ao longo do dia."}
	if len(out) == 0 {
		res["aviso"] = "Nenhum produto à venda encontrado com esse nome."
	}
	return res, nil
}

func (x *sessao) informacoesLoja(ctx context.Context, _ json.RawMessage) (any, error) {
	res := map[string]any{}
	err := x.s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := x.lojaAtual(ctx, tx); err != nil {
			return err
		}
		var fantasia, logr, num, comp, bairro, cidade, uf, cep, tel, cel string
		err := tx.QueryRow(ctx, `SELECT coalesce(f.fantasia, ''), coalesce(f.logradouro, ''), coalesce(f.numero, ''), coalesce(f.complemento, ''), coalesce(f.bairro, ''),
			coalesce(f.cidade, ''), coalesce(f.uf, ''), coalesce(f.cep, ''), coalesce(f.telefone, ''), coalesce(f.celular, '')
			FROM lojas l LEFT JOIN fiscal_lojas f ON f.loja_id = l.id WHERE l.id = $1`, x.loja).Scan(&fantasia, &logr, &num, &comp, &bairro, &cidade, &uf, &cep, &tel, &cel)
		if err != nil {
			return err
		}
		nome := fantasia
		if nome == "" {
			nome = x.lojaNome
		}
		res["loja"] = nome
		if logr != "" {
			end := strings.TrimSpace(logr + ", " + num)
			for _, p := range []string{comp, bairro, strings.TrimSpace(cidade + " - " + uf), cep} {
				if strings.Trim(p, " -") != "" {
					end += ", " + strings.Trim(p, " -")
				}
			}
			res["endereco"] = end
		} else {
			res["endereco"] = "não cadastrado"
		}
		if tel = strings.TrimSpace(tel); tel != "" {
			res["telefone"] = tel
		} else if cel = strings.TrimSpace(cel); cel != "" {
			res["telefone"] = cel
		}
		if x.cfg.HorarioLoja != "" {
			res["horario_de_funcionamento"] = x.cfg.HorarioLoja
		} else {
			res["horario_de_funcionamento"] = "não informado"
		}
		return nil
	})
	if err != nil {
		return nil, errors.New("não foi possível consultar agora")
	}
	return res, nil
}

// dddEFim separa o DDD e os 8 últimos dígitos de um celular do Brasil no formato do webhook (55 + DDD + 9 dígitos). Qualquer outra forma (11 dígitos
// soltos, número estrangeiro) nunca é «completada» com um DDD: o contato fica sem cadastro.
func dddEFim(contato string) (ddd, fim string, ok bool) {
	if len(contato) != 13 || !strings.HasPrefix(contato, "55") {
		return "", "", false
	}
	if !br.SoDigitos(contato) {
		return "", "", false
	}
	return contato[2:4], contato[5:], true
}

// identificar acha o cliente cadastrado dono do telefone desta conversa. É estrito: DDD e os 8 últimos dígitos iguais e UM único cadastro.
// Dois cadastros com o mesmo telefone, ou nenhum, e a IA não fala de pedido nenhum.
func (x *sessao) identificar(ctx context.Context, tx pgx.Tx) error {
	if x.achou {
		return nil
	}
	x.achou = true
	ddd, fim, ok := dddEFim(x.contato)
	if !ok {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT id, nome FROM (
			SELECT id, nome, CASE WHEN length(d) >= 12 AND left(d, 2) = '55' THEN substr(d, 3) ELSE d END AS n
			FROM (SELECT id, nome, regexp_replace(coalesce(celular, ''), '\D', '', 'g') AS d FROM pessoas WHERE deleted_at IS NULL AND papel = 'cliente' AND ativo
			      UNION ALL
			      SELECT id, nome, regexp_replace(coalesce(telefone, ''), '\D', '', 'g') FROM pessoas WHERE deleted_at IS NULL AND papel = 'cliente' AND ativo) t) q
		WHERE length(n) IN (10, 11) AND left(n, 2) = $1 AND right(n, 8) = $2 GROUP BY id, nome LIMIT 2`, ddd, fim)
	if err != nil {
		return err
	}
	type pessoa struct {
		id   uuid.UUID
		nome string
	}
	ps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (pessoa, error) {
		var p pessoa
		return p, r.Scan(&p.id, &p.nome)
	})
	if err != nil {
		return err
	}
	if len(ps) == 1 {
		x.cliente, x.clienteNm = &ps[0].id, ps[0].nome
	}
	return nil
}

// primeiroNome é o que a IA usa para cumprimentar: só letras, no máximo 30.
func primeiroNome(nome string) string {
	f := strings.Fields(nome)
	if len(f) == 0 {
		return ""
	}
	var b strings.Builder
	for _, r := range f[0] {
		if r == '-' || r == '\'' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || r >= 0xC0 {
			b.WriteRune(r)
		}
		if b.Len() >= 30 {
			break
		}
	}
	return b.String()
}

func (x *sessao) meusPedidos(ctx context.Context, args json.RawMessage) (any, error) {
	var a struct {
		Numero *int64 `json:"numero"`
	}
	if len(args) > 0 {
		_ = json.Unmarshal(args, &a) //json:ok argumentos opcionais do modelo, ausentes ou inválidos usam os padrões
	}
	type pedido struct {
		Numero  int64    `json:"numero"`
		Data    string   `json:"data"`
		Situ    string   `json:"situacao"`
		Total   string   `json:"total"`
		Entrega string   `json:"previsao_de_entrega,omitempty"`
		Itens   []string `json:"itens"`
	}
	out := []pedido{}
	var naoIdent bool
	err := x.s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := x.identificar(ctx, tx); err != nil {
			return err
		}
		if x.cliente == nil {
			naoIdent = true
			return nil
		}
		// O cliente é o desta conversa; o número do pedido só FILTRA entre os pedidos dele. Pedido de outra pessoa nunca aparece.
		rows, err := tx.Query(ctx, `SELECT p.id, p.numero_venda, to_char(p.data_venda, 'DD/MM/YYYY'), coalesce(s.nome, ''), p.total::text, coalesce(to_char(p.prazo_entrega, 'DD/MM/YYYY'), '')
			FROM pedidos p LEFT JOIN situacoes_pedido s ON s.id = p.situacao_venda_id
			WHERE p.cliente_id = $1 AND p.etapa = 'venda' AND p.deleted_at IS NULL AND p.numero_venda IS NOT NULL AND ($2::bigint IS NULL OR p.numero_venda = $2)
			ORDER BY p.data_venda DESC NULLS LAST, p.numero_venda DESC LIMIT 5`, *x.cliente, a.Numero)
		if err != nil {
			return err
		}
		type ref struct {
			id uuid.UUID
			p  pedido
		}
		refs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ref, error) {
			var f ref
			var total string
			err := r.Scan(&f.id, &f.p.Numero, &f.p.Data, &f.p.Situ, &total, &f.p.Entrega)
			f.p.Total, f.p.Itens = reais(total), []string{}
			return f, err
		})
		if err != nil {
			return err
		}
		for _, f := range refs {
			it, err := tx.Query(ctx, `SELECT i.nome, pit.quantidade::text FROM pedido_itens pit JOIN itens i ON i.id = pit.item_id WHERE pit.pedido_id = $1 ORDER BY pit.ordem LIMIT 6`, f.id)
			if err != nil {
				return err
			}
			f.p.Itens, err = pgx.CollectRows(it, func(r pgx.CollectableRow) (string, error) {
				var n, q string
				if err := r.Scan(&n, &q); err != nil {
					return "", err
				}
				qd := num.DecOuZero(q)
				return qd.String() + " x " + n, nil
			})
			if err != nil {
				return err
			}
			out = append(out, f.p)
		}
		return nil
	})
	if err != nil {
		return nil, errors.New("não foi possível consultar agora")
	}
	if naoIdent {
		return map[string]any{"erro": "Este telefone não está vinculado a um único cadastro de cliente. Não informe pedidos: encaminhe para um atendente."}, nil
	}
	if len(out) == 0 {
		return map[string]any{"pedidos": out, "aviso": "Nenhum pedido encontrado para este cliente" + map[bool]string{true: " com esse número", false: ""}[a.Numero != nil] + "."}, nil
	}
	return map[string]any{"pedidos": out}, nil
}

func (x *sessao) encaminharAtendente(_ context.Context, args json.RawMessage) (any, error) {
	var a struct {
		Motivo string `json:"motivo"`
	}
	_ = json.Unmarshal(args, &a) //json:ok argumentos opcionais do modelo, ausentes ou inválidos usam os padrões
	if !motivoValido(a.Motivo) {
		a.Motivo = MotivoNaoSei
	}
	if x.encaminhar == "" {
		x.encaminhar = a.Motivo
	}
	return map[string]string{"resultado": "A conversa será passada para uma pessoa. Não responda mais nada sobre este assunto."}, nil
}
