package rotas

import (
	"bytes"
	"context"
	"encoding/base64"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Execução no ponto de venda do cliente (trade): o supervisor monta campanhas com checklist de presença e pesquisa rápida; o vendedor
// preenche na visita, fotografa a gôndola e conclui. Tudo cabe na fila sem sinal do Modo vendedor (execução e cada foto são itens da fila,
// com o id gerado no aparelho). Ausente no checklist é ruptura e alimenta o painel do supervisor e o alerta da próxima visita.

const maxFotosExec = 8
const maxBytesFotoExec = 600 << 10 // 614400: o mesmo teto do CHECK de crm_exec_fotos (a foto do aparelho já vem reduzida)

// ---------- Campanhas ----------

func (s *Service) lerCampanhas(ctx context.Context, tx pgx.Tx, so_vigentes bool, id *uuid.UUID) ([]CampanhaExec, error) {
	hoje := br.DataEm(s.agora())
	rows, err := tx.Query(ctx, `SELECT c.id, c.nome, c.ativa, c.inicio::text, c.fim::text,
			(c.ativa AND (c.inicio IS NULL OR c.inicio <= $1::date) AND (c.fim IS NULL OR c.fim >= $1::date))
		FROM crm_exec_campanhas c WHERE c.deleted_at IS NULL AND ($2::uuid IS NULL OR c.id = $2)
		  AND (NOT $3::boolean OR (c.ativa AND (c.inicio IS NULL OR c.inicio <= $1::date) AND (c.fim IS NULL OR c.fim >= $1::date)))
		ORDER BY c.ativa DESC, lower(c.nome), c.id`, hoje, id, so_vigentes)
	if err != nil {
		return nil, err
	}
	out := []CampanhaExec{}
	for rows.Next() {
		c := CampanhaExec{Itens: []ItemExec{}}
		if err := rows.Scan(&c.ID, &c.Nome, &c.Ativa, &c.Inicio, &c.Fim, &c.Vigente); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		ir, err := tx.Query(ctx, `SELECT id, tipo, texto, opcoes, obrigatorio, ordem FROM crm_exec_itens WHERE campanha_id = $1 AND ativo ORDER BY ordem, created_at, id`, out[i].ID)
		if err != nil {
			return nil, err
		}
		for ir.Next() {
			var it ItemExec
			if err := ir.Scan(&it.ID, &it.Tipo, &it.Texto, &it.Opcoes, &it.Obrigatorio, &it.Ordem); err != nil {
				ir.Close()
				return nil, err
			}
			if it.Opcoes == nil {
				it.Opcoes = []string{}
			}
			out[i].Itens = append(out[i].Itens, it)
		}
		ir.Close()
		if err := ir.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// CampanhasExec lista as campanhas de execução com os itens. O vendedor só vê as vigentes; o supervisor, todas.
func (s *Service) CampanhasExec(ctx context.Context, vigentes bool) ([]CampanhaExec, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return nil, err
	}
	var out []CampanhaExec
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		if !gestorCRM(ctx, tx) {
			vigentes = true
		}
		out, err = s.lerCampanhas(ctx, tx, vigentes, nil)
		return err
	})
	return out, err
}

func validarCampanha(in CampanhaExecInput) (nome string, ini, fim *time.Time, err error) {
	f := apperr.Fields{}
	nome = strings.TrimSpace(in.Nome)
	if nome == "" {
		f.Add("nome", "Informe o nome da campanha.")
	}
	if in.Inicio != nil {
		ini = num.Data(f, "inicio", *in.Inicio, false)
	}
	if in.Fim != nil {
		fim = num.Data(f, "fim", *in.Fim, false)
	}
	if ini != nil && fim != nil && fim.Before(*ini) {
		f.Add("fim", "O fim não pode ser antes do início.")
	}
	for i, it := range in.Itens {
		if strings.TrimSpace(it.Texto) == "" {
			f.Add("itens", "Todo item precisa de um texto.")
		}
		if it.Tipo == "escolha" {
			n := 0
			for _, o := range it.Opcoes {
				if strings.TrimSpace(o) != "" {
					n++
				}
			}
			if n < 2 {
				f.Add("itens", "A pergunta «"+strings.TrimSpace(it.Texto)+"» precisa de pelo menos duas opções.")
			}
		}
		_ = i
	}
	return nome, ini, fim, f.Err()
}

func (s *Service) gravarCampanha(ctx context.Context, tx pgx.Tx, id uuid.UUID, in CampanhaExecInput) error {
	f := apperr.Fields{}
	existentes := map[uuid.UUID]bool{}
	rows, err := tx.Query(ctx, `SELECT id FROM crm_exec_itens WHERE campanha_id = $1`, id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var x uuid.UUID
		if err := rows.Scan(&x); err != nil {
			rows.Close()
			return err
		}
		existentes[x] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	mantidos := map[uuid.UUID]bool{}
	for i, it := range in.Itens {
		opcoes := []string{}
		if it.Tipo == "escolha" {
			for _, o := range it.Opcoes {
				if o = strings.TrimSpace(o); o != "" {
					opcoes = append(opcoes, o)
				}
			}
		}
		if it.ID != nil {
			if !existentes[*it.ID] {
				f.Add("itens", "Item de outra campanha.")
				continue
			}
			mantidos[*it.ID] = true
			var respondido bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM crm_exec_respostas WHERE item_id = $1)`, *it.ID).Scan(&respondido); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE crm_exec_itens SET tipo = CASE WHEN $6 THEN tipo ELSE $2 END, texto = $3, opcoes = $4, obrigatorio = $5, ordem = $7, ativo = true WHERE id = $1`,
				*it.ID, it.Tipo, strings.TrimSpace(it.Texto), opcoes, it.Obrigatorio, respondido, i); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO crm_exec_itens (campanha_id, tipo, texto, opcoes, obrigatorio, ordem) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, it.Tipo, strings.TrimSpace(it.Texto), opcoes, it.Obrigatorio, i); err != nil {
			return err
		}
	}
	if err := f.Err(); err != nil {
		return err
	}
	for _, x := range slices.SortedFunc(maps.Keys(existentes), func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }) {
		if mantidos[x] {
			continue
		}
		var respondido bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM crm_exec_respostas WHERE item_id = $1)`, x).Scan(&respondido); err != nil {
			return err
		}
		if respondido {
			_, err = tx.Exec(ctx, `UPDATE crm_exec_itens SET ativo = false WHERE id = $1`, x)
		} else {
			_, err = tx.Exec(ctx, `DELETE FROM crm_exec_itens WHERE id = $1`, x)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) CriarCampanhaExec(ctx context.Context, in CampanhaExecInput) (CampanhaExec, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return CampanhaExec{}, err
	}
	nome, ini, fim, err := validarCampanha(in)
	if err != nil {
		return CampanhaExec{}, err
	}
	ativa := in.Ativa == nil || *in.Ativa
	var out CampanhaExec
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO crm_exec_campanhas (nome, ativa, inicio, fim) VALUES ($1, $2, $3, $4) RETURNING id`, nome, ativa, ini, fim).Scan(&id); err != nil {
			return err
		}
		if err := s.gravarCampanha(ctx, tx, id, in); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "crm_exec_campanhas", id, "criar", map[string]any{"nome": nome, "itens": len(in.Itens)}); err != nil {
			return err
		}
		l, err := s.lerCampanhas(ctx, tx, false, &id)
		if err != nil || len(l) == 0 {
			return err
		}
		out = l[0]
		return nil
	})
	return out, err
}

func (s *Service) SalvarCampanhaExec(ctx context.Context, id uuid.UUID, in CampanhaExecInput) (CampanhaExec, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return CampanhaExec{}, err
	}
	nome, ini, fim, err := validarCampanha(in)
	if err != nil {
		return CampanhaExec{}, err
	}
	var out CampanhaExec
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE crm_exec_campanhas SET nome = $2, ativa = coalesce($3, ativa), inicio = $4, fim = $5, updated_at = now() WHERE id = $1 AND deleted_at IS NULL`, id, nome, in.Ativa, ini, fim)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Campanha")
		}
		if err := s.gravarCampanha(ctx, tx, id, in); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "crm_exec_campanhas", id, "editar", map[string]any{"nome": nome, "itens": len(in.Itens)}); err != nil {
			return err
		}
		l, err := s.lerCampanhas(ctx, tx, false, &id)
		if err != nil || len(l) == 0 {
			return err
		}
		out = l[0]
		return nil
	})
	return out, err
}

func (s *Service) ApagarCampanhaExec(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE crm_exec_campanhas SET deleted_at = now(), ativa = false WHERE id = $1 AND deleted_at IS NULL`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Campanha")
		}
		return audit.Log(ctx, tx, "crm_exec_campanhas", id, "apagar", nil)
	})
}

// ---------- A execução do vendedor ----------

func (in ExecucaoInput) validarBasico() error {
	f := apperr.Fields{}
	if in.Status == "concluida" && in.ConcluidaEm == nil {
		f.Add("concluida_em", "Informe a hora em que a execução foi concluída.")
	}
	seen := map[uuid.UUID]bool{}
	for _, r := range in.Respostas {
		if seen[r.ItemID] {
			f.Add("respostas", "Há duas respostas para o mesmo item.")
		}
		seen[r.ItemID] = true
	}
	return f.Err()
}

// respostaLida é a resposta do jeito que o banco guarda: só o campo que o tipo do item usa.
type respostaLida struct {
	item     uuid.UUID
	presenca string
	num      *decimal.Decimal
	texto    string
}

// lerResposta separa o campo que o tipo do item usa; ok=false é resposta em branco. f recebe o número que não se lê.
func lerResposta(f apperr.Fields, tipo string, r RespostaExec) (l respostaLida, ok bool) {
	l.item = r.ItemID
	switch tipo {
	case "presenca":
		l.presenca = r.Presenca
		return l, r.Presenca != ""
	case "preco", "numero":
		if r.ValorNum == nil || strings.TrimSpace(*r.ValorNum) == "" {
			return l, false
		}
		d := num.Moeda(f, "respostas", *r.ValorNum)
		l.num = &d
		return l, true
	case "escolha":
		l.texto = r.ValorTexto
		return l, strings.TrimSpace(r.ValorTexto) != ""
	case "sim_nao":
		l.texto = r.ValorTexto
		return l, r.ValorTexto != ""
	}
	return l, true
}

// chave escreve a resposta num formato só, para comparar o que chegou com o que está gravado.
func (l respostaLida) chave() string {
	v := ""
	if l.num != nil {
		v = num.S2(*l.num)
	}
	return l.item.String() + "|" + l.presenca + "|" + v + "|" + l.texto
}

// mesmoConteudo diz se o envio repete o que a execução concluída já guarda: respostas, observação e a visita (quando os dois a têm).
// As horas não entram: o aparelho as refaz a cada envio. Item que não existe mais só conta se veio respondido.
func mesmoConteudo(ctx context.Context, tx pgx.Tx, in ExecucaoInput) (bool, error) {
	var nota string
	var visita *uuid.UUID
	var gravadas []string
	if err := tx.QueryRow(ctx, `SELECT x.nota, x.visita_id, ARRAY(SELECT r.item_id::text || '|' || coalesce(r.presenca, '') || '|' || coalesce(r.valor_num::text, '') || '|' || coalesce(r.valor_texto, '')
			FROM crm_exec_respostas r WHERE r.execucao_id = x.id)
		FROM crm_execucoes x WHERE x.id = $1`, in.ID).Scan(&nota, &visita, &gravadas); err != nil {
		return false, err
	}
	if strings.TrimSpace(in.Nota) != nota || (visita != nil && in.VisitaID != nil && *visita != *in.VisitaID) {
		return false, nil
	}
	rows, err := tx.Query(ctx, `SELECT id, tipo FROM crm_exec_itens WHERE campanha_id = $1`, in.CampanhaID)
	if err != nil {
		return false, err
	}
	tipos := map[uuid.UUID]string{}
	var id uuid.UUID
	var tipo string
	if _, err := pgx.ForEachRow(rows, []any{&id, &tipo}, func() error { tipos[id] = tipo; return nil }); err != nil {
		return false, err
	}
	f := apperr.Fields{}
	chegaram := []string{}
	for _, r := range in.Respostas {
		t, existe := tipos[r.ItemID]
		if !existe {
			if r.Presenca != "" || r.ValorTexto != "" || (r.ValorNum != nil && *r.ValorNum != "") {
				return false, nil
			}
			continue
		}
		if l, ok := lerResposta(f, t, r); ok {
			chegaram = append(chegaram, l.chave())
		}
	}
	slices.Sort(chegaram)
	slices.Sort(gravadas)
	return f.Err() == nil && slices.Equal(chegaram, gravadas), nil
}

// gravarRespostas confere cada resposta com o item da campanha e devolve (ausentes, pendentes). Na conclusão, item obrigatório sem resposta recusa.
func gravarRespostas(ctx context.Context, tx pgx.Tx, exec uuid.UUID, campanha uuid.UUID, in ExecucaoInput) (ausentes, pendentes int, err error) {
	rows, err := tx.Query(ctx, `SELECT id, tipo, texto, opcoes, obrigatorio FROM crm_exec_itens WHERE campanha_id = $1 AND ativo`, campanha)
	if err != nil {
		return 0, 0, err
	}
	type item struct {
		tipo, texto string
		opcoes      []string
		obrig       bool
	}
	itens := map[uuid.UUID]item{}
	for rows.Next() {
		var id uuid.UUID
		var it item
		if err := rows.Scan(&id, &it.tipo, &it.texto, &it.opcoes, &it.obrig); err != nil {
			rows.Close()
			return 0, 0, err
		}
		itens[id] = it
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	f := apperr.Fields{}
	respondidos := map[uuid.UUID]bool{}
	var linhas []respostaLida
	for _, r := range in.Respostas {
		it, ok := itens[r.ItemID]
		if !ok {
			f.Add("respostas", "Há resposta para um item que não é da campanha.")
			continue
		}
		l, respondida := lerResposta(f, it.tipo, r)
		if !respondida {
			continue
		}
		switch {
		case l.presenca == "ausente":
			ausentes++
		case l.num != nil && l.num.IsNegative():
			f.Add("respostas", "«"+it.texto+"»: o valor não pode ser negativo.")
		case it.tipo == "escolha" && !slices.Contains(it.opcoes, l.texto):
			f.Add("respostas", "«"+it.texto+"»: escolha uma das opções.")
		case it.tipo == "sim_nao" && l.texto != "sim" && l.texto != "nao":
			f.Add("respostas", "«"+it.texto+"»: responda sim ou não.")
		}
		respondidos[r.ItemID] = true
		linhas = append(linhas, l)
	}
	for id, it := range itens {
		if respondidos[id] {
			continue
		}
		if it.tipo == "presenca" {
			pendentes++
		}
		if it.obrig && in.Status == "concluida" {
			f.Add("respostas", "Falta responder «"+it.texto+"».")
		}
	}
	if err := f.Err(); err != nil {
		return 0, 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM crm_exec_respostas WHERE execucao_id = $1`, exec); err != nil {
		return 0, 0, err
	}
	for _, l := range linhas {
		if _, err := tx.Exec(ctx, `INSERT INTO crm_exec_respostas (execucao_id, item_id, presenca, valor_num, valor_texto) VALUES ($1, $2, nullif($3, ''), $4, $5)`, exec, l.item, l.presenca, l.num, l.texto); err != nil {
			return 0, 0, err
		}
	}
	return ausentes, pendentes, nil
}

// codigoExecucaoNaoMuda marca a recusa que reenviar não resolve: o aparelho não oferece «Tentar de novo» nem manda as fotos da tentativa
// (`pages/campo/exec-local.ts`).
const codigoExecucaoNaoMuda = "execucao-nao-muda"

// SalvarExecucao grava (ou atualiza) a execução do vendedor num cliente da carteira. Reenviar o mesmo id é seguro; depois de concluída,
// ela não muda mais: um segundo «Concluir» com outro conteúdo é recusado (409), para o aparelho guardar as respostas.
func (s *Service) SalvarExecucao(ctx context.Context, in ExecucaoInput) (Execucao, error) {
	if err := perms.Require(ctx, PermVisitar); err != nil {
		return Execucao{}, err
	}
	if err := in.validarBasico(); err != nil {
		return Execucao{}, err
	}
	var out Execucao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		vend, _, err := vendedorDoPrincipal(ctx, tx)
		if err != nil {
			return err
		}
		if err := clienteDoVendedor(ctx, tx, in.ClienteID, false); err != nil {
			return err
		}
		var ativa bool
		if err := tx.QueryRow(ctx, `SELECT ativa FROM crm_exec_campanhas WHERE id = $1 AND deleted_at IS NULL`, in.CampanhaID).Scan(&ativa); err == pgx.ErrNoRows {
			return apperr.Invalid(map[string]string{"campanha_id": "Campanha não encontrada."})
		} else if err != nil {
			return err
		}
		if in.VisitaID != nil {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM visitas WHERE id = $1 AND pessoa_id = $2 AND vendedor_id = $3`, *in.VisitaID, in.ClienteID, vend).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return apperr.Invalid(map[string]string{"visita_id": "A visita não é deste cliente e vendedor."})
			}
		}
		// Reenvios simultâneos do mesmo id (fila sem sinal): cria se não existe e relê; quem perdeu a corrida vê a linha do outro e segue.
		if _, err := tx.Exec(ctx, `INSERT INTO crm_execucoes (id, campanha_id, pessoa_id, vendedor_id, visita_id, iniciada_em) VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (id) DO NOTHING`,
			in.ID, in.CampanhaID, in.ClienteID, vend, in.VisitaID, in.IniciadaEm); err != nil {
			return err
		}
		var dono, cli, camp uuid.UUID
		var status string
		if err := tx.QueryRow(ctx, `SELECT vendedor_id, pessoa_id, campanha_id, status FROM crm_execucoes WHERE id = $1 FOR UPDATE`, in.ID).Scan(&dono, &cli, &camp, &status); err == pgx.ErrNoRows {
			return apperr.ConflictCode(codigoExecucaoNaoMuda, "Já existe outra execução com este identificador.") // id de outra empresa: a linha existe, mas não é visível
		} else if err != nil {
			return err
		}
		if dono != vend || cli != in.ClienteID || camp != in.CampanhaID {
			return apperr.ConflictCode(codigoExecucaoNaoMuda, "Já existe outra execução com este identificador.")
		}
		if status == "concluida" {
			// «rascunho» atrasado passa calado; o que chega como concluído tem de ser o que já está gravado
			if in.Status == "concluida" {
				igual, err := mesmoConteudo(ctx, tx, in)
				if err != nil {
					return err
				}
				if !igual {
					return apperr.ConflictCode(codigoExecucaoNaoMuda, "Esta execução já foi concluída com respostas diferentes e não muda mais. Confira o que está no sistema e, se precisar, faça uma nova execução neste cliente.")
				}
			}
			out, err = s.lerExecucao(ctx, tx, in.ID, true)
			return err
		}
		aus, pend, err := gravarRespostas(ctx, tx, in.ID, in.CampanhaID, in)
		if err != nil {
			return err
		}
		var concl *time.Time
		if in.Status == "concluida" {
			concl = in.ConcluidaEm
		}
		if _, err := tx.Exec(ctx, `UPDATE crm_execucoes SET status = $2, concluida_em = $3, nota = $4, ausentes = $5, pendentes = $6, visita_id = coalesce($7, visita_id), updated_at = now() WHERE id = $1`,
			in.ID, in.Status, concl, strings.TrimSpace(in.Nota), aus, pend, in.VisitaID); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "crm_execucoes", in.ID, in.Status, map[string]any{"cliente_id": in.ClienteID, "ausentes": aus}); err != nil {
			return err
		}
		out, err = s.lerExecucao(ctx, tx, in.ID, true)
		return err
	})
	return out, err
}

// decodificarFotoExec valida a foto da gôndola (data URL) e devolve os bytes e o tipo.
func decodificarFotoExec(f apperr.Fields, s string) ([]byte, string) {
	cab, dados, ok := strings.Cut(strings.TrimSpace(s), ",")
	if !ok || !strings.HasPrefix(cab, "data:image/") || !strings.HasSuffix(cab, ";base64") {
		f.Add("foto", "A foto deve ser uma imagem (data URL base64).")
		return nil, ""
	}
	b, err := base64.StdEncoding.DecodeString(dados)
	if err != nil || len(b) < 16 {
		f.Add("foto", "A foto não é uma imagem válida.")
		return nil, ""
	}
	var tipo string
	switch {
	case bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}):
		tipo = "image/jpeg"
	case bytes.HasPrefix(b, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
		tipo = "image/png"
	case len(b) > 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		tipo = "image/webp"
	default:
		f.Add("foto", "A foto deve ser JPEG, PNG ou WebP.")
		return nil, ""
	}
	if len(b) > maxBytesFotoExec {
		f.Add("foto", "A foto é grande demais (até 600 KB).")
		return nil, ""
	}
	return b, tipo
}

// EnviarFotoExec guarda uma foto da gôndola numa execução do próprio vendedor (no máximo 8). Reenviar o mesmo id não duplica.
func (s *Service) EnviarFotoExec(ctx context.Context, exec, foto uuid.UUID, in FotoExecInput) (FotoExec, error) {
	if err := perms.Require(ctx, PermVisitar); err != nil {
		return FotoExec{}, err
	}
	f := apperr.Fields{}
	b, tipo := decodificarFotoExec(f, in.Foto)
	if err := f.Err(); err != nil {
		return FotoExec{}, err
	}
	out := FotoExec{ID: foto, Legenda: strings.TrimSpace(in.Legenda), TiradaEm: in.TiradaEm}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		vend, _, err := vendedorDoPrincipal(ctx, tx)
		if err != nil {
			return err
		}
		var dono uuid.UUID
		// FOR UPDATE serializa os envios da mesma execução: o limite de 8 fotos vale mesmo com reenvios simultâneos
		if err := tx.QueryRow(ctx, `SELECT vendedor_id FROM crm_execucoes WHERE id = $1 FOR UPDATE`, exec).Scan(&dono); err == pgx.ErrNoRows || (err == nil && dono != vend) {
			return apperr.NotFound("Execução")
		} else if err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM crm_exec_fotos WHERE execucao_id = $1 AND id <> $2`, exec, foto).Scan(&n); err != nil {
			return err
		}
		if n >= maxFotosExec {
			return apperr.Invalid(map[string]string{"foto": "Cada execução leva no máximo 8 fotos."})
		}
		tag, err := tx.Exec(ctx, `INSERT INTO crm_exec_fotos (id, execucao_id, legenda, foto, foto_tipo, tirada_em) VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (id) DO NOTHING`, foto, exec, out.Legenda, b, tipo, in.TiradaEm)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 { // reenvio: só vale se a foto já é desta execução
			var ex uuid.UUID
			if err := tx.QueryRow(ctx, `SELECT execucao_id FROM crm_exec_fotos WHERE id = $1`, foto).Scan(&ex); err == pgx.ErrNoRows || (err == nil && ex != exec) {
				return apperr.Conflict("Já existe outra foto com este identificador.")
			} else if err != nil {
				return err
			}
		}
		return err
	})
	return out, err
}

const execCols = `x.id, x.campanha_id, c.nome, x.pessoa_id, p.nome, x.vendedor_id, f.nome, x.visita_id, x.status, x.iniciada_em, x.concluida_em, x.nota, x.ausentes, x.pendentes,
	(SELECT count(*) FROM crm_exec_fotos z WHERE z.execucao_id = x.id)::int`
const execFrom = ` FROM crm_execucoes x JOIN crm_exec_campanhas c ON c.id = x.campanha_id JOIN pessoas p ON p.id = x.pessoa_id JOIN funcionarios f ON f.id = x.vendedor_id`

func scanExec(r pgx.Row) (Execucao, error) {
	e := Execucao{Respostas: []RespostaVista{}, Fotos: []FotoExec{}}
	err := r.Scan(&e.ID, &e.CampanhaID, &e.Campanha, &e.ClienteID, &e.Cliente, &e.VendedorID, &e.Vendedor, &e.VisitaID, &e.Status, &e.IniciadaEm, &e.ConcluidaEm, &e.Nota, &e.Ausentes, &e.Pendentes, &e.FotosQtd)
	return e, err
}

// lerExecucao devolve a execução (com respostas e fotos se detalhe). O vendedor comum só enxerga as próprias.
func (s *Service) lerExecucao(ctx context.Context, tx pgx.Tx, id uuid.UUID, detalhe bool) (Execucao, error) {
	e, err := scanExec(tx.QueryRow(ctx, `SELECT `+execCols+execFrom+` WHERE x.id = $1`, id))
	if err == pgx.ErrNoRows {
		return e, apperr.NotFound("Execução")
	}
	if err != nil {
		return e, err
	}
	if !gestorCRM(ctx, tx) {
		own, _, err := vendedorDoPrincipal(ctx, tx)
		if err != nil {
			return e, err
		}
		if e.VendedorID != own {
			return e, apperr.NotFound("Execução")
		}
	}
	if !detalhe {
		return e, nil
	}
	rows, err := tx.Query(ctx, `SELECT i.id, i.texto, i.tipo, coalesce(r.presenca, ''), r.valor_num::text, coalesce(r.valor_texto, '')
		FROM crm_exec_respostas r JOIN crm_exec_itens i ON i.id = r.item_id WHERE r.execucao_id = $1 ORDER BY i.ordem, i.created_at, i.id`, id)
	if err != nil {
		return e, err
	}
	for rows.Next() {
		var r RespostaVista
		if err := rows.Scan(&r.ItemID, &r.Texto, &r.Tipo, &r.Presenca, &r.ValorNum, &r.ValorTexto); err != nil {
			rows.Close()
			return e, err
		}
		e.Respostas = append(e.Respostas, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return e, err
	}
	fr, err := tx.Query(ctx, `SELECT id, legenda, tirada_em FROM crm_exec_fotos WHERE execucao_id = $1 ORDER BY tirada_em, id`, id)
	if err != nil {
		return e, err
	}
	defer fr.Close()
	for fr.Next() {
		var x FotoExec
		if err := fr.Scan(&x.ID, &x.Legenda, &x.TiradaEm); err != nil {
			return e, err
		}
		e.Fotos = append(e.Fotos, x)
	}
	return e, fr.Err()
}

func (s *Service) VerExecucao(ctx context.Context, id uuid.UUID) (Execucao, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return Execucao{}, err
	}
	var out Execucao
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		out, err = s.lerExecucao(ctx, tx, id, true)
		return err
	})
	return out, err
}

// FotoDaExecucao devolve os bytes de uma foto (quem vê a execução).
func (s *Service) FotoDaExecucao(ctx context.Context, exec, foto uuid.UUID) ([]byte, string, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return nil, "", err
	}
	var b []byte
	var tipo string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.lerExecucao(ctx, tx, exec, false); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT foto, foto_tipo FROM crm_exec_fotos WHERE id = $1 AND execucao_id = $2`, foto, exec).Scan(&b, &tipo); err == pgx.ErrNoRows {
			return apperr.NotFound("Foto")
		} else {
			return err
		}
	})
	return b, tipo, err
}

func (s *Service) periodoExec(ctx context.Context, de, ate string) (string, string, error) {
	f := apperr.Fields{}
	hoje := s.agora()
	if ate == "" {
		ate = br.DataEm(hoje)
	}
	if de == "" {
		de = br.DataEm(hoje.AddDate(0, 0, -30))
	}
	a, b := dataValida(f, "de", de), dataValida(f, "ate", ate)
	if err := f.Err(); err != nil {
		return "", "", err
	}
	if b.Before(a) {
		return "", "", apperr.Invalid(map[string]string{"ate": "A data final não pode ser antes da inicial."})
	}
	if b.Sub(a) > 366*24*time.Hour {
		return "", "", apperr.Invalid(map[string]string{"ate": "O período pode ter no máximo um ano."})
	}
	return de, ate, nil
}

func (s *Service) ListarExecucoes(ctx context.Context, fl FiltroExecucoes) (PaginaExecucoes, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return PaginaExecucoes{}, err
	}
	de, ate, err := s.periodoExec(ctx, fl.De, fl.Ate)
	if err != nil {
		return PaginaExecucoes{}, err
	}
	f := apperr.Fields{}
	uid := func(campo, v string) *uuid.UUID {
		if v == "" {
			return nil
		}
		id, err := uuid.Parse(v)
		if err != nil {
			f.Add(campo, "Identificador inválido.")
			return nil
		}
		return &id
	}
	vend, cli := uid("vendedor_id", fl.VendedorID), uid("cliente_id", fl.ClienteID)
	if err := f.Err(); err != nil {
		return PaginaExecucoes{}, err
	}
	jan := db.NovaJanela(fl.Page, fl.PerPage, 50, 200)
	out := PaginaExecucoes{Items: []Execucao{}, Page: jan.Page, PerPage: jan.Per}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if !gestorCRM(ctx, tx) {
			own, _, err := vendedorDoPrincipal(ctx, tx)
			if err != nil {
				return err
			}
			vend = &own
		}
		limite, argsJ := jan.SQLParam(6)
		rows, err := tx.Query(ctx, `SELECT `+execCols+`, count(*) OVER ()`+execFrom+`
			WHERE (x.iniciada_em AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN $1::date AND $2::date AND ($3::uuid IS NULL OR x.vendedor_id = $3)
			  AND ($4::uuid IS NULL OR x.pessoa_id = $4) AND (NOT $5::boolean OR (x.status = 'concluida' AND x.ausentes > 0))
			ORDER BY x.iniciada_em DESC, x.id`+limite, append([]any{de, ate, vend, cli, fl.ComRuptura}, argsJ...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			e := Execucao{Respostas: []RespostaVista{}, Fotos: []FotoExec{}}
			if err := rows.Scan(&e.ID, &e.CampanhaID, &e.Campanha, &e.ClienteID, &e.Cliente, &e.VendedorID, &e.Vendedor, &e.VisitaID, &e.Status, &e.IniciadaEm, &e.ConcluidaEm, &e.Nota, &e.Ausentes, &e.Pendentes, &e.FotosQtd, &out.Total); err != nil {
				return err
			}
			out.Items = append(out.Items, e)
		}
		return rows.Err()
	})
	return out, err
}

// ResumoExecucao: o que o supervisor lê no painel: execuções feitas, rupturas por item (clientes com o item ausente na última execução),
// preço do concorrente por pergunta e o placar por vendedor.
func (s *Service) ResumoExecucao(ctx context.Context, de, ate, vendedor string) (ResumoExecucao, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return ResumoExecucao{}, err
	}
	de, ate, err := s.periodoExec(ctx, de, ate)
	if err != nil {
		return ResumoExecucao{}, err
	}
	var vend *uuid.UUID
	if vendedor != "" {
		id, err := uuid.Parse(vendedor)
		if err != nil {
			return ResumoExecucao{}, apperr.Invalid(map[string]string{"vendedor_id": "Identificador inválido."})
		}
		vend = &id
	}
	out := ResumoExecucao{De: de, Ate: ate, Rupturas: []ItemRuptura{}, Precos: []PrecoConcorrente{}, PorVendedor: []ExecVendedor{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if !gestorCRM(ctx, tx) {
			own, _, err := vendedorDoPrincipal(ctx, tx)
			if err != nil {
				return err
			}
			vend = &own
		}
		const noPeriodo = `(x.iniciada_em AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN $1::date AND $2::date AND ($3::uuid IS NULL OR x.vendedor_id = $3)`
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE x.status = 'concluida')::int, count(*) FILTER (WHERE x.status = 'rascunho')::int,
				count(*) FILTER (WHERE x.status = 'concluida' AND x.ausentes > 0)::int, coalesce(sum((SELECT count(*) FROM crm_exec_fotos z WHERE z.execucao_id = x.id)), 0)::int
			FROM crm_execucoes x WHERE `+noPeriodo, de, ate, vend).Scan(&out.Concluidas, &out.Rascunhos, &out.ComRuptura, &out.Fotos); err != nil {
			return err
		}
		rr, err := tx.Query(ctx, `WITH ult AS (SELECT DISTINCT ON (x.pessoa_id, x.campanha_id) x.id, x.pessoa_id FROM crm_execucoes x WHERE x.status = 'concluida' AND `+noPeriodo+`
				ORDER BY x.pessoa_id, x.campanha_id, x.concluida_em DESC)
			SELECT i.texto, count(DISTINCT u.pessoa_id)::int FROM ult u JOIN crm_exec_respostas r ON r.execucao_id = u.id AND r.presenca = 'ausente' JOIN crm_exec_itens i ON i.id = r.item_id
			GROUP BY i.texto ORDER BY 2 DESC, 1 LIMIT 10`, de, ate, vend)
		if err != nil {
			return err
		}
		for rr.Next() {
			var x ItemRuptura
			if err := rr.Scan(&x.Texto, &x.Clientes); err != nil {
				rr.Close()
				return err
			}
			out.Rupturas = append(out.Rupturas, x)
		}
		rr.Close()
		if err := rr.Err(); err != nil {
			return err
		}
		pr, err := tx.Query(ctx, `SELECT i.texto, round(avg(r.valor_num), 2)::text, min(r.valor_num)::text, max(r.valor_num)::text, count(*)::int
			FROM crm_execucoes x JOIN crm_exec_respostas r ON r.execucao_id = x.id JOIN crm_exec_itens i ON i.id = r.item_id AND i.tipo = 'preco'
			WHERE x.status = 'concluida' AND r.valor_num IS NOT NULL AND `+noPeriodo+` GROUP BY i.texto ORDER BY i.texto LIMIT 20`, de, ate, vend)
		if err != nil {
			return err
		}
		for pr.Next() {
			var x PrecoConcorrente
			if err := pr.Scan(&x.Texto, &x.Media, &x.Min, &x.Max, &x.Coletas); err != nil {
				pr.Close()
				return err
			}
			out.Precos = append(out.Precos, x)
		}
		pr.Close()
		if err := pr.Err(); err != nil {
			return err
		}
		vr, err := tx.Query(ctx, `SELECT f.id, f.nome, count(*) FILTER (WHERE x.status = 'concluida')::int, count(*) FILTER (WHERE x.status = 'concluida' AND x.ausentes > 0)::int
			FROM crm_execucoes x JOIN funcionarios f ON f.id = x.vendedor_id WHERE `+noPeriodo+` GROUP BY f.id, f.nome ORDER BY 3 DESC, f.nome`, de, ate, vend)
		if err != nil {
			return err
		}
		defer vr.Close()
		for vr.Next() {
			var x ExecVendedor
			if err := vr.Scan(&x.VendedorID, &x.Nome, &x.Concluidas, &x.ComRuptura); err != nil {
				return err
			}
			out.PorVendedor = append(out.PorVendedor, x)
		}
		return vr.Err()
	})
	return out, err
}
