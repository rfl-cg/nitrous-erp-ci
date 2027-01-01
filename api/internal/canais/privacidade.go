package canais

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Privacidade (LGPD) dos canais: o canal avisa que o aplicativo foi desinstalado, que um consumidor pediu a anonimização ou os dados dele, ou
// que a loja deve ser apagada (Nuvemshop: app/uninstalled, customers/redact, customers/data_request, store/redact). O que fazemos, e o que NÃO:
//   - NUNCA apagamos nem alteramos documento fiscal. A NF-e (XML, chave, destinatário na nota) e os lançamentos financeiros do pedido ficam
//     pelo prazo legal de 5 anos (CTN art. 195, parágrafo único). Só os campos que não são fiscais são anonimizados.
//   - customers/redact: anonimiza o apelido do comprador no pedido do canal, o endereço de entrega do pedido de venda e, quando o cliente foi
//     criado SÓ pela importação de pedidos desse canal e todos os pedidos dele estão entre os a anonimizar, o cadastro do cliente (nome,
//     documento, contatos, endereços). Cliente que também comprou por fora, ou que tem pedido que o canal não mandou anonimizar, fica como está.
//   - customers/data_request: monta a exportação do que guardamos do consumidor (cadastro, pedidos do canal) e avisa no sino quem administra
//     os canais; a empresa a entrega ao consumidor (o aviso do canal diz que o lojista é quem envia).
//   - store/redact: desconecta, apaga anúncios, tarefas, avisos, atividade e pedidos de dados da conta e esvazia o comprador dos pedidos do
//     canal. A conta, os pedidos de venda, as notas e os clientes cadastrados seguem (histórico fiscal e contábil do lojista).
//   - app/uninstalled: desconecta a conta na hora (sem esperar o 401 seguinte).

const anonimo = "Cliente anonimizado (LGPD)"

// corpoPrivacidade é o que lemos do corpo bruto do aviso. O corpo já veio assinado, mas só serve para saber QUEM e QUAIS pedidos.
type corpoPrivacidade struct {
	Cliente struct {
		ID            any    `json:"id"`
		Email         string `json:"email"`
		Identificacao string `json:"identification"`
	} `json:"customer"`
	Anonimizar  []any `json:"orders_to_redact"`
	Pedidos     []any `json:"orders_requested"`
	Solicitacao struct {
		ID any `json:"id"`
	} `json:"data_request"`
}

func lerCorpoPrivacidade(corpo []byte) corpoPrivacidade {
	var c corpoPrivacidade
	d := json.NewDecoder(bytes.NewReader(corpo))
	d.UseNumber()
	_ = d.Decode(&c)
	return c
}

func idTexto(v any) string {
	switch t := v.(type) {
	case json.Number:
		return t.String()
	case string:
		return strings.TrimSpace(t)
	case float64:
		return fmt.Sprintf("%.0f", t)
	}
	return ""
}

func idsTexto(vs []any) []string {
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		if s := idTexto(v); s != "" && len(s) <= 40 && len(out) < 500 {
			out = append(out, s)
		}
	}
	return out
}

// tratarPrivacidade trata um aviso de privacidade ou de desinstalação, dentro da transação do aviso.
func (s *Service) tratarPrivacidade(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, a avisoReservado) error {
	ctx = sistema(ctx, tenant)
	var situacao string
	if err := tx.QueryRow(ctx, `SELECT situacao FROM mkt_contas WHERE id = $1 FOR UPDATE`, a.Conta.ID).Scan(&situacao); err != nil {
		return err
	}
	switch a.Topico {
	case TopicoDesinstalado:
		if situacao == SituacaoDesconectada {
			return nil
		}
		return s.desconectarTx(ctx, tx, a.Conta, "desconectada", "O aplicativo foi desinstalado no canal: conta desconectada.")
	case TopicoClienteRedact:
		return s.anonimizarCliente(ctx, tx, a.Conta, lerCorpoPrivacidade(a.Corpo))
	case TopicoClienteDados:
		return s.exportarCliente(ctx, tx, a.Conta, lerCorpoPrivacidade(a.Corpo))
	case TopicoLojaRedact:
		if situacao != SituacaoDesconectada {
			if err := s.desconectarTx(ctx, tx, a.Conta, "desconectada", "Conta desconectada a pedido do canal (excluir os dados da loja)."); err != nil {
				return err
			}
		}
		return s.apagarLoja(ctx, tx, a)
	}
	return nil
}

func marcaImportacao(canal string) string {
	return "Cadastrado pela importação de pedidos do " + nomeDoCanal(canal) + ".%"
}

// clientesDoConsumidor acha os clientes (pessoas) ligados ao consumidor: os dos pedidos citados e o que tem o mesmo CPF/CNPJ ou e-mail.
// So = true devolve só os criados pela importação do canal.
func clientesDoConsumidor(ctx context.Context, tx pgx.Tx, conta ContaRef, c corpoPrivacidade, pedidosExt []string, so bool) ([]uuid.UUID, error) {
	doc := conector.DocumentoDoComprador(c.Cliente.Identificacao)
	email := texto.NormalizarEmail(c.Cliente.Email)
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT p.id FROM pessoas p
		WHERE p.papel = 'cliente' AND p.deleted_at IS NULL AND ($5 OR p.observacoes LIKE $4) AND (
		  p.id IN (SELECT v.cliente_id FROM pedidos v JOIN mkt_pedidos m ON m.pedido_id = v.id WHERE m.conta_id = $1 AND m.ext_pedido_id = ANY($2) AND v.cliente_id IS NOT NULL)
		  OR ($3 <> '' AND p.documento = $3) OR ($6 <> '' AND lower(p.email) = $6))
		LIMIT 50`, conta.ID, pedidosExt, doc, marcaImportacao(conta.Canal), !so, email)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// anonimizarCliente aplica o customers/redact (veja o resumo no topo do arquivo).
func (s *Service) anonimizarCliente(ctx context.Context, tx pgx.Tx, conta ContaRef, c corpoPrivacidade) error {
	exts := idsTexto(c.Anonimizar)
	var vendas []uuid.UUID
	if len(exts) > 0 {
		rows, err := tx.Query(ctx, `SELECT pedido_id FROM mkt_pedidos WHERE conta_id = $1 AND ext_pedido_id = ANY($2) AND pedido_id IS NOT NULL`, conta.ID, exts)
		if err != nil {
			return err
		}
		if vendas, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
			return err
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE mkt_pedidos SET comprador_apelido = '', atualizado_em = now() WHERE conta_id = $1 AND ext_pedido_id = ANY($2)`, conta.ID, exts)
	if err != nil {
		return err
	}
	pedidosAnon := tag.RowsAffected()
	if len(vendas) > 0 {
		// o endereço de entrega do pedido de venda não é dado fiscal (a NF-e guarda o próprio destinatário e continua intacta)
		if _, err := tx.Exec(ctx, `UPDATE pedidos SET endereco_entrega = NULL WHERE id = ANY($1)`, vendas); err != nil {
			return err
		}
	}
	candidatos, err := clientesDoConsumidor(ctx, tx, conta, c, exts, true)
	if err != nil {
		return err
	}
	clientesAnon := 0
	for _, cli := range candidatos {
		var outros bool
		// o cliente só é anonimizado se TODOS os pedidos dele são pedidos deste canal que o canal mandou anonimizar
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pedidos v WHERE v.cliente_id = $1 AND NOT EXISTS
			(SELECT 1 FROM mkt_pedidos m WHERE m.pedido_id = v.id AND m.conta_id = $2 AND m.ext_pedido_id = ANY($3)))`, cli, conta.ID, exts).Scan(&outros); err != nil {
			return err
		}
		if outros {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE pessoas SET nome = $2, razao_social = NULL, documento = NULL, rg = NULL, data_nascimento = NULL, ie = NULL, im = NULL, responsavel = NULL,
			email = NULL, telefone = NULL, celular = NULL, fax = NULL, site = NULL, foto_key = NULL, campos_extras = '{}', busca = '', ativo = false,
			observacoes = 'Dados pessoais anonimizados a pedido do canal de venda (LGPD). Documentos fiscais já emitidos são mantidos pelo prazo legal.', updated_at = now()
			WHERE id = $1`, cli, anonimo); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM pessoa_enderecos WHERE pessoa_id = $1`, cli); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM pessoa_contatos WHERE pessoa_id = $1`, cli); err != nil {
			return err
		}
		clientesAnon++
	}
	if err := audit.Log(ctx, tx, "canal_conta", conta.ID, "privacidade_anonimizacao", map[string]any{"pedidos": pedidosAnon, "clientes": clientesAnon}); err != nil {
		return err
	}
	return s.registrar(ctx, tx, conta.ID, "privacidade", "info",
		fmt.Sprintf("Dados pessoais anonimizados a pedido do canal (LGPD): %s e %s. As notas fiscais não foram alteradas.", texto.Plural(int(pedidosAnon), "pedido", "pedidos"), texto.Plural(clientesAnon, "cliente", "clientes")), nil)
}

// exportarCliente monta o que guardamos do consumidor e avisa quem administra os canais.
func (s *Service) exportarCliente(ctx context.Context, tx pgx.Tx, conta ContaRef, c corpoPrivacidade) error {
	exts := idsTexto(c.Pedidos)
	if len(exts) == 0 {
		exts = idsTexto(c.Anonimizar)
	}
	solicitacao := idTexto(c.Solicitacao.ID)
	if solicitacao == "" {
		solicitacao = "cliente-" + idTexto(c.Cliente.ID)
	}
	export := map[string]any{
		"gerado_em":  s.agora().UTC().Format(time.RFC3339),
		"canal":      nomeDoCanal(conta.Canal),
		"consumidor": map[string]any{"id_no_canal": idTexto(c.Cliente.ID), "email": c.Cliente.Email, "documento": conector.DocumentoDoComprador(c.Cliente.Identificacao)},
		"observacao": "Dados que o Nitrous mantém deste consumidor para a empresa. Notas fiscais emitidas são mantidas por 5 anos por obrigação legal (CTN art. 195).",
	}
	rows, err := tx.Query(ctx, `SELECT ext_pedido_id, status_canal, criado_canal_em, bruto, frete_comprador, itens, coalesce((SELECT chave FROM notas_fiscais n WHERE n.id = m.nota_id), '')
		FROM mkt_pedidos m WHERE conta_id = $1 AND ext_pedido_id = ANY($2) ORDER BY criado_canal_em`, conta.ID, exts)
	if err != nil {
		return err
	}
	pedidos := []map[string]any{}
	for rows.Next() {
		var ext, status, chave string
		var criado *time.Time
		var bruto, frete string
		var itens json.RawMessage
		if err := rows.Scan(&ext, &status, &criado, &bruto, &frete, &itens, &chave); err != nil {
			rows.Close()
			return err
		}
		pedidos = append(pedidos, map[string]any{"pedido_no_canal": ext, "status": status, "criado_em": criado, "total_mercadorias": bruto, "frete": frete, "itens": itens, "chave_nfe": chave})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	export["pedidos"] = pedidos
	clientes, err := clientesDoConsumidor(ctx, tx, conta, c, exts, false)
	if err != nil {
		return err
	}
	cadastros := []map[string]any{}
	for _, id := range clientes {
		var nome, razao, doc, email, tel, cel string
		if err := tx.QueryRow(ctx, `SELECT nome, coalesce(razao_social, ''), coalesce(documento, ''), coalesce(email, ''), coalesce(telefone, ''), coalesce(celular, '') FROM pessoas WHERE id = $1`, id).
			Scan(&nome, &razao, &doc, &email, &tel, &cel); err != nil {
			return err
		}
		ends := []map[string]string{}
		er, err := tx.Query(ctx, `SELECT coalesce(cep, ''), coalesce(logradouro, ''), coalesce(numero, ''), coalesce(complemento, ''), coalesce(bairro, ''), coalesce(cidade, ''), coalesce(uf, '') FROM pessoa_enderecos WHERE pessoa_id = $1 ORDER BY ordem`, id)
		if err != nil {
			return err
		}
		for er.Next() {
			var cep, lg, num, comp, bairro, cidade, uf string
			if err := er.Scan(&cep, &lg, &num, &comp, &bairro, &cidade, &uf); err != nil {
				er.Close()
				return err
			}
			ends = append(ends, map[string]string{"cep": cep, "logradouro": lg, "numero": num, "complemento": comp, "bairro": bairro, "cidade": cidade, "uf": uf})
		}
		er.Close()
		if err := er.Err(); err != nil {
			return err
		}
		cadastros = append(cadastros, map[string]any{"nome": nome, "razao_social": razao, "documento": doc, "email": email, "telefone": tel, "celular": cel, "enderecos": ends})
	}
	export["cadastro_no_nitrous"] = cadastros
	id := uuid.Must(uuid.NewV7())
	tag, err := tx.Exec(ctx, `INSERT INTO mkt_privacidade (id, tenant_id, conta_id, ext_solicitacao_id, ext_cliente_id, dados) VALUES ($1, app_tenant(), $2, $3, $4, $5)
		ON CONFLICT (conta_id, ext_solicitacao_id) DO NOTHING`, id, conta.ID, solicitacao, idTexto(c.Cliente.ID), export)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil // o canal repetiu o pedido: a exportação já existe
	}
	loja := conta.LojaID
	if err := eventos.PublicarNaLoja(ctx, tx, eventos.CanalPrivacidadeDados, id, &loja, map[string]any{"id": id, "canal": conta.Canal, "conta_id": conta.ID, "loja_id": loja,
		"titulo": "Pedido de dados de um consumidor (" + nomeDoCanal(conta.Canal) + ")",
		"texto":  "Um consumidor solicitou os dados que a empresa mantém sobre ele. A exportação está pronta em Vendas online › Dados de consumidores: baixe e entregue ao consumidor (a " + nomeDoCanal(conta.Canal) + " não envia por você)."}); err != nil {
		return err
	}
	if err := audit.Log(ctx, tx, "canal_conta", conta.ID, "privacidade_dados", map[string]any{"solicitacao": id}); err != nil {
		return err
	}
	return s.registrar(ctx, tx, conta.ID, "privacidade", "aviso", "Um consumidor solicitou os próprios dados pelo canal (LGPD). A exportação está pronta para a empresa entregar.", map[string]any{"solicitacao": id.String()})
}

// apagarLoja aplica o store/redact (veja o resumo no topo do arquivo). A conta já está desconectada.
func (s *Service) apagarLoja(ctx context.Context, tx pgx.Tx, a avisoReservado) error {
	conta := a.Conta.ID
	for _, q := range []string{
		`DELETE FROM mkt_anuncios WHERE conta_id = $1`, // as variações vão junto (ON DELETE CASCADE)
		`DELETE FROM mkt_jobs WHERE conta_id = $1`,
		`DELETE FROM mkt_privacidade WHERE conta_id = $1`,
		`DELETE FROM mkt_log WHERE conta_id = $1`,
		`UPDATE mkt_pedidos SET comprador_apelido = '', pendencia = '', nfe_erro = '', atualizado_em = now() WHERE conta_id = $1`,
		`UPDATE mkt_contas SET apelido = 'Loja removida a pedido do canal', escopos = '{}', updated_at = now() WHERE id = $1`,
	} {
		if _, err := tx.Exec(ctx, q, conta); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mkt_avisos WHERE conta_id = $1 AND id <> $2`, conta, a.ID); err != nil {
		return err
	}
	if err := audit.Log(ctx, tx, "canal_conta", conta, "privacidade_loja_apagada", map[string]any{"canal": a.Conta.Canal}); err != nil {
		return err
	}
	return s.registrar(ctx, tx, conta, "privacidade", "info", "Dados da loja excluídos a pedido do canal (LGPD). Pedidos de venda, notas fiscais e clientes cadastrados foram mantidos.", nil)
}

// ---------- pedidos de dados: lista e entrega ----------

type SolicitacaoPrivacidadeCanal struct {
	ID               uuid.UUID  `json:"id"`
	ContaID          uuid.UUID  `json:"conta_id"`
	Canal            string     `json:"canal"`
	ContaApelido     string     `json:"conta_apelido"`
	ExtSolicitacaoID string     `json:"ext_solicitacao_id"`
	CriadoEm         time.Time  `json:"criado_em"`
	EntregueEm       *time.Time `json:"entregue_em" required:"false"`
	PrazoEm          string     `json:"prazo_em" doc:"Último dia do prazo (AAAA-MM-DD): 15 dias da chegada do pedido (LGPD, art. 19, II)"`
	NoPrazo          bool       `json:"no_prazo" doc:"Entregue até o prazo ou, se ainda não entregue, com o prazo em aberto"`
}

type SolicitacaoPrivacidadeDetalheCanal struct {
	SolicitacaoPrivacidadeCanal
	Dados map[string]any `json:"dados" type:"object" doc:"Exportação dos dados do consumidor, para a empresa entregar a ele"`
}

// colunasPrivacidade: o pedido com o prazo contado no dia de São Paulo; $1 é `cadastros.PrazoTitularDias`, o mesmo dos pedidos da ficha, e
// $2 o agora do sistema (`s.agora()`).
const colunasPrivacidade = `p.id, p.conta_id, c.canal, c.apelido, p.ext_solicitacao_id, p.criado_em, p.entregue_em,
	((p.criado_em AT TIME ZONE 'America/Sao_Paulo')::date + $1::int)::text,
	(coalesce(p.entregue_em, $2::timestamptz) AT TIME ZONE 'America/Sao_Paulo')::date <= (p.criado_em AT TIME ZONE 'America/Sao_Paulo')::date + $1::int`

func (x *SolicitacaoPrivacidadeCanal) destinos(mais ...any) []any {
	return append([]any{&x.ID, &x.ContaID, &x.Canal, &x.ContaApelido, &x.ExtSolicitacaoID, &x.CriadoEm, &x.EntregueEm, &x.PrazoEm, &x.NoPrazo}, mais...)
}

// ListarPrivacidade lista os pedidos de dados de consumidores das contas das lojas a que a pessoa tem acesso. Requer canais.configurar.
func (s *Service) ListarPrivacidade(ctx context.Context) ([]SolicitacaoPrivacidadeCanal, error) {
	if err := perms.Require(ctx, PermConfigurar); err != nil {
		return nil, err
	}
	out := []SolicitacaoPrivacidadeCanal{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colunasPrivacidade+` FROM mkt_privacidade p JOIN mkt_contas c ON c.id = p.conta_id
			WHERE (NOT $3 OR c.loja_id = ANY($4)) ORDER BY p.criado_em DESC LIMIT 200`, cadastros.PrazoTitularDias, s.agora(), restrito, lojas)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (SolicitacaoPrivacidadeCanal, error) {
			var x SolicitacaoPrivacidadeCanal
			return x, r.Scan(x.destinos()...)
		})
		return err
	})
	return out, err
}

// ObterPrivacidade devolve a exportação de um pedido de dados.
func (s *Service) ObterPrivacidade(ctx context.Context, id uuid.UUID) (SolicitacaoPrivacidadeDetalheCanal, error) {
	var out SolicitacaoPrivacidadeDetalheCanal
	if err := perms.Require(ctx, PermConfigurar); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja uuid.UUID
		err := tx.QueryRow(ctx, `SELECT `+colunasPrivacidade+`, p.dados, c.loja_id FROM mkt_privacidade p JOIN mkt_contas c ON c.id = p.conta_id WHERE p.id = $3`, cadastros.PrazoTitularDias, s.agora(), id).
			Scan(out.destinos(&out.Dados, &loja)...)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Pedido de dados")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "canal_conta", out.ContaID, "privacidade_exportacao_vista", map[string]any{"solicitacao": id})
	})
	return out, err
}

// MarcarPrivacidadeEntregue registra que a empresa entregou os dados ao consumidor.
func (s *Service) MarcarPrivacidadeEntregue(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, PermConfigurar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var conta, loja uuid.UUID
		err := tx.QueryRow(ctx, `SELECT p.conta_id, c.loja_id FROM mkt_privacidade p JOIN mkt_contas c ON c.id = p.conta_id WHERE p.id = $1 FOR UPDATE OF p`, id).Scan(&conta, &loja)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Pedido de dados")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mkt_privacidade SET entregue_em = coalesce(entregue_em, now()) WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "canal_conta", conta, "privacidade_entregue", map[string]any{"solicitacao": id})
	})
}
