package pacote

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// LojaPacote é uma loja do pacote.
type LojaPacote struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome"`
	CNPJ string    `json:"cnpj"`
}

// noMes: a data da coluna (no fuso de Brasília) cai no mês que começa em $mes (o dia 1).
func noMes(col, mes string) string {
	d := "(" + col + " AT TIME ZONE 'America/Sao_Paulo')::date"
	return "(" + d + " >= " + mes + "::date AND " + d + " < (" + mes + "::date + interval '1 month')::date)"
}

// Só entra no pacote o que tem valor fiscal: produção e fora do emissor simulado. Nota de homologação ou de teste fica de fora.
const (
	nfeEmitida   = `n.status IN ('autorizada','cancelada','denegada') AND n.ambiente = 1 AND NOT n.simulado AND coalesce(n.xml,'') <> ''`
	nfeTeste     = `n.status IN ('autorizada','cancelada','denegada') AND (n.ambiente <> 1 OR n.simulado)`
	nfseEmitida  = `n.status IN ('aprovada','cancelada','denegada') AND n.ambiente = 1 AND NOT n.simulada AND coalesce(n.xml,'') <> ''`
	nfseTeste    = `n.status IN ('aprovada','cancelada','denegada') AND (n.ambiente <> 1 OR n.simulada)`
	recebidaXML  = `c.tipo = 'nfe' AND coalesce(c.xml,'') <> '' AND position('<resNFe' in left(c.xml, 600)) = 0`
	recebidaSo   = `c.tipo = 'nfe' AND position('<resNFe' in left(c.xml, 600)) > 0`
	eventoNFe    = `e.status = 'registrado' AND coalesce(e.xml,'') <> '' AND NOT e.simulado AND n.deleted_at IS NULL AND n.ambiente = 1 AND NOT n.simulado`
	eventoNFeMes = `(%s OR %s)`
)

// lojasPedidas lê os ids de loja em texto. Ilegível é recusado: descartado, uma lista só com ele viraria «todas as lojas».
func lojasPedidas(textos []string) ([]uuid.UUID, error) {
	f := apperr.Fields{}
	var out []uuid.UUID
	for _, s := range textos {
		if id, ok := db.IDFiltro(f, "loja_ids", s); ok {
			out = append(out, id)
		}
	}
	return out, f.Err()
}

// lojasDoPacote resolve as lojas pedidas: nenhuma = todas as que a pessoa acessa. Confere que são da empresa e que a pessoa pode usá-las.
func lojasDoPacote(ctx context.Context, tx pgx.Tx, pedidas []uuid.UUID) (lojas []LojaPacote, todas bool, err error) {
	permitidas, irrestrito, err := perms.Lojas(ctx, tx)
	if err != nil {
		return nil, false, err
	}
	rows, err := tx.Query(ctx, `SELECT id, nome, coalesce(cnpj,'') FROM lojas ORDER BY ativo DESC, nome`)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	empresa := map[uuid.UUID]LojaPacote{}
	var ordem []uuid.UUID
	for rows.Next() {
		var l LojaPacote
		if err := rows.Scan(&l.ID, &l.Nome, &l.CNPJ); err != nil {
			return nil, false, err
		}
		empresa[l.ID] = l
		ordem = append(ordem, l.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	if len(pedidas) == 0 {
		for _, id := range ordem {
			if irrestrito || slices.Contains(permitidas, id) {
				lojas = append(lojas, empresa[id])
			}
		}
		if len(lojas) == 0 {
			return nil, false, apperr.Forbidden("Você não tem acesso a nenhuma loja.")
		}
		return lojas, true, nil
	}
	vistos := map[uuid.UUID]bool{}
	for _, id := range pedidas {
		if vistos[id] {
			continue
		}
		vistos[id] = true
		l, ok := empresa[id]
		if !ok {
			return nil, false, apperr.Invalid(map[string]string{"loja_ids": "Loja não encontrada."})
		}
		if !irrestrito && !slices.Contains(permitidas, id) {
			return nil, false, apperr.SemAcessoLoja()
		}
		lojas = append(lojas, l)
	}
	return lojas, false, nil
}

func idsDasLojas(ls []LojaPacote) []uuid.UUID {
	return num.IDs(ls, func(l LojaPacote) uuid.UUID { return l.ID })
}

// Contagem é o que entra no pacote, antes de gerar.
type Contagem struct {
	Mes   string       `json:"mes" doc:"AAAA-MM"`
	Lojas []LojaPacote `json:"lojas"`
	Todas bool         `json:"todas_lojas"`

	NFe       int `json:"nfe" doc:"XML de NF-e emitidas"`
	NFCe      int `json:"nfce" doc:"XML de NFC-e emitidas"`
	NFSe      int `json:"nfse" doc:"XML de NFS-e emitidas"`
	Recebidas int `json:"recebidas" doc:"XML de NF-e recebidas"`

	EventosNFe  int `json:"eventos_nfe" doc:"Cancelamentos, cartas de correção e inutilizações de NF-e"`
	EventosNFCe int `json:"eventos_nfce"`
	EventosNFSe int `json:"eventos_nfse"`

	TotalXML     int   `json:"total_xml" doc:"XML de notas do que está escolhido"`
	TotalEventos int   `json:"total_eventos" doc:"XML de eventos do que está escolhido"`
	Bytes        int64 `json:"bytes_estimados" doc:"Tamanho aproximado do ZIP"`

	EmDigitacao  int `json:"em_digitacao" doc:"Notas ainda em digitação: não entram no pacote"`
	ForaProducao int `json:"fora_producao" doc:"Notas de homologação ou de teste: não entram no pacote"`
	SoResumo     int `json:"so_resumo" doc:"Notas recebidas de que só chegou o resumo da SEFAZ: sem XML completo, não entram"`

	EmailDisponivel bool   `json:"email_disponivel" doc:"Há por onde enviar e-mail (servidor próprio da empresa ou o da plataforma)"`
	EmailContador   string `json:"email_contador" doc:"E-mail do contador guardado na configuração do envio automático"`
}

// somaBytes = XML + eventos escolhidos (descomprimidos); o ZIP fica em torno de um quinto.
type bytesPorTipo struct{ nfe, nfce, nfse, rec, eventos int64 }

// somarEventos lê as linhas «modelo, quantidade, bytes» (eventos das notas e inutilizações) e as fecha. A quantidade soma sempre,
// na NF-e (55) ou na NFC-e; os bytes só entram quando o modelo está marcado no conteúdo.
func somarEventos(rows pgx.Rows, c Conteudo, out *Contagem, bytesEventos *int64) error {
	for rows.Next() {
		var modelo int16
		var q int
		var bytes int64
		if err := rows.Scan(&modelo, &q, &bytes); err != nil {
			rows.Close()
			return err
		}
		if modelo == 55 {
			out.EventosNFe += q
		} else {
			out.EventosNFCe += q
		}
		if (modelo == 55 && c.NFe) || (modelo == 65 && c.NFCe) {
			*bytesEventos += bytes
		}
	}
	rows.Close()
	return rows.Err()
}

// permContar: só lê (sem efeito algum), então quem pode ver as notas também conta o que entraria no pacote.
const permContar = Permissao + "|fiscal.notas.ver"

// ContarPorTexto é o Contar de quem recebe os ids de loja em texto (a API HTTP). A permissão vem antes da leitura dos ids: sem ela
// a resposta é 403, mesmo com id errado.
func (s *Service) ContarPorTexto(ctx context.Context, mes string, lojas []string, cont *Conteudo) (Contagem, error) {
	if err := perms.Require(ctx, permContar); err != nil {
		return Contagem{}, err
	}
	ids, err := lojasPedidas(lojas)
	if err != nil {
		return Contagem{}, err
	}
	return s.Contar(ctx, mes, ids, cont)
}

// Contar conta, no mês e nas lojas, o que entra no pacote. Quem não tem a permissão não conta.
func (s *Service) Contar(ctx context.Context, mes string, lojaIDs []uuid.UUID, cont *Conteudo) (Contagem, error) {
	var out Contagem
	if err := perms.Require(ctx, permContar); err != nil {
		return out, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "loja_ids", len(lojaIDs), texto.MaxLojas, "A lista de lojas") {
		return out, f.Err()
	}
	m, err := s.parseMes(mes)
	if err != nil {
		return out, err
	}
	c := conteudoOu(cont)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, todas, err := lojasDoPacote(ctx, tx, lojaIDs)
		if err != nil {
			return err
		}
		out, err = contar(ctx, tx, m, lojas, todas, c)
		if err != nil {
			return err
		}
		var cfgEmail string
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT email FROM pacote_contador_config WHERE tenant_id = app_tenant()), '')`).Scan(&cfgEmail); err != nil {
			return err
		}
		if perms.Has(ctx, Permissao) { // o e-mail do contador é da configuração do pacote
			out.EmailContador = cfgEmail
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	out.EmailDisponivel = s.emailDisponivel(ctx)
	return out, nil
}

func contar(ctx context.Context, tx pgx.Tx, mes time.Time, lojas []LojaPacote, todas bool, c Conteudo) (Contagem, error) {
	out := Contagem{Mes: mes.Format("2006-01"), Lojas: lojas, Todas: todas}
	ids, dia1 := idsDasLojas(lojas), mes.Format("2006-01-02")
	var b bytesPorTipo

	rows, err := tx.Query(ctx, `SELECT n.modelo,
			count(*) FILTER (WHERE `+nfeEmitida+`), coalesce(sum(octet_length(n.xml)) FILTER (WHERE `+nfeEmitida+`), 0),
			count(*) FILTER (WHERE `+nfeTeste+`), count(*) FILTER (WHERE n.status = 'rascunho')
		FROM notas_fiscais n WHERE n.deleted_at IS NULL AND n.loja_id = ANY($1) AND `+noMes("n.emissao", "$2")+` GROUP BY n.modelo`, ids, dia1)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var modelo int16
		var emitidas, teste, rascunho int
		var bytes int64
		if err := rows.Scan(&modelo, &emitidas, &bytes, &teste, &rascunho); err != nil {
			rows.Close()
			return out, err
		}
		if modelo == 55 {
			out.NFe, b.nfe = emitidas, bytes
		} else {
			out.NFCe, b.nfce = emitidas, bytes
		}
		if (modelo == 55 && c.NFe) || (modelo == 65 && c.NFCe) {
			out.ForaProducao += teste
			out.EmDigitacao += rascunho
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}

	var teste, aberta int
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE `+nfseEmitida+`), coalesce(sum(octet_length(n.xml)) FILTER (WHERE `+nfseEmitida+`), 0),
			count(*) FILTER (WHERE `+nfseTeste+`), count(*) FILTER (WHERE n.status = 'aberta')
		FROM notas_servico n WHERE n.deleted_at IS NULL AND n.loja_id = ANY($1) AND `+noMes("n.emissao", "$2"), ids, dia1).Scan(&out.NFSe, &b.nfse, &teste, &aberta); err != nil {
		return out, err
	}
	if c.NFSe {
		out.ForaProducao += teste
		out.EmDigitacao += aberta
	}

	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE `+recebidaXML+`), coalesce(sum(octet_length(c.xml)) FILTER (WHERE `+recebidaXML+`), 0),
			count(*) FILTER (WHERE `+recebidaSo+`)
		FROM notas_compras c WHERE c.deleted_at IS NULL AND c.loja_id = ANY($1) AND `+noMes("c.created_at", "$2"), ids, dia1).Scan(&out.Recebidas, &b.rec, &out.SoResumo); err != nil {
		return out, err
	}
	if !c.Recebidas {
		out.SoResumo = 0
	}

	// Eventos das NF-e e NFC-e: os registrados na SEFAZ de notas do mês ou ocorridos no mês (um cancelamento tardio entra no mês em que aconteceu).
	rows, err = tx.Query(ctx, `SELECT n.modelo, count(*), coalesce(sum(octet_length(e.xml)), 0)
		FROM nota_eventos e JOIN notas_fiscais n ON n.id = e.nota_id
		WHERE `+eventoNFe+` AND n.loja_id = ANY($1) AND (`+noMes("n.emissao", "$2")+` OR `+noMes("e.created_at", "$2")+`) GROUP BY n.modelo`, ids, dia1)
	if err != nil {
		return out, err
	}
	if err := somarEventos(rows, c, &out, &b.eventos); err != nil {
		return out, err
	}
	rows, err = tx.Query(ctx, `SELECT i.modelo, count(*), coalesce(sum(octet_length(i.xml)), 0) FROM fiscal_inutilizacoes i
		WHERE i.status = 'homologada' AND coalesce(i.xml,'') <> '' AND NOT i.simulado AND i.loja_id = ANY($1) AND `+noMes("i.created_at", "$2")+` GROUP BY i.modelo`, ids, dia1)
	if err != nil {
		return out, err
	}
	if err := somarEventos(rows, c, &out, &b.eventos); err != nil {
		return out, err
	}
	var bEvSe int64
	if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(sum(octet_length(n.xml_evento)), 0) FROM notas_servico n
		WHERE n.deleted_at IS NULL AND n.status = 'cancelada' AND coalesce(n.xml_evento,'') <> '' AND n.ambiente = 1 AND NOT n.simulada AND n.loja_id = ANY($1)
		AND (`+noMes("n.emissao", "$2")+` OR `+noMes("coalesce(n.cancelada_em, n.emissao)", "$2")+`)`, ids, dia1).Scan(&out.EventosNFSe, &bEvSe); err != nil {
		return out, err
	}
	if c.NFSe {
		b.eventos += bEvSe
	}

	if c.NFe {
		out.TotalXML += out.NFe
		out.TotalEventos += out.EventosNFe
		out.Bytes += b.nfe
	}
	if c.NFCe {
		out.TotalXML += out.NFCe
		out.TotalEventos += out.EventosNFCe
		out.Bytes += b.nfce
	}
	if c.NFSe {
		out.TotalXML += out.NFSe
		out.TotalEventos += out.EventosNFSe
		out.Bytes += b.nfse
	}
	if c.Recebidas {
		out.TotalXML += out.Recebidas
		out.Bytes += b.rec
	}
	out.Bytes = (out.Bytes + b.eventos) / 5
	return out, nil
}

func (c Contagem) vazio() bool { return c.TotalXML+c.TotalEventos == 0 }

var _ = br.Doc
