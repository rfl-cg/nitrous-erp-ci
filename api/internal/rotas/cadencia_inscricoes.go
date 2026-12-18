package rotas

import (
	"nitrous/api/internal/platform/num"

	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
)

// CRM-G04: inscrições (a cadência aplicada a um cliente, prospecção ou oportunidade) e as ações do vendedor sobre o passo pendente.
// Nada aqui envia mensagem sozinho: «enviar» é a confirmação do vendedor, só com consentimento do contato.

// ComMensageria liga a fila de WhatsApp: o passo de mensagem só é oferecido (e enviado, a pedido do vendedor) por ela.
func (s *Service) ComMensageria(m *mensageria.Service) *Service { s.msg = m; return s }

// ComRelogio troca o relógio do serviço (só para teste): o dia dos passos e da rotina de cadências sai dele.
func (s *Service) ComRelogio(f func() time.Time) *Service { s.agora = f; return s }

func (s *Service) hoje() string { return br.DataEm(s.agora()) }

const inscricaoCols = `i.id, i.cadencia_id, c.nome, i.pessoa_id, i.prospeccao_id, i.oportunidade_id,
	CASE WHEN o.id IS NOT NULL THEN coalesce(nullif(pe.nome, ''), nullif(pe.razao_social, ''), '') || ' · ' || o.titulo
	     ELSE coalesce(nullif(pe.nome, ''), nullif(pe.razao_social, ''), pr.nome, '') END,
	coalesce(nullif(pe.nome, ''), nullif(pe.razao_social, ''), pr.nome, ''),
	coalesce(nullif(pe.celular, ''), nullif(pe.telefone, ''), pr.telefone, ''),
	i.vendedor_id, fu.nome, i.iniciada_em::text, i.situacao, i.motivo_parada, i.feitos, i.pulados, i.criada_em,
	p.ordem, p.dias_depois, p.tipo, p.titulo, p.texto, i.proximo_em::text,
	(SELECT count(*) FROM crm_cadencia_passos x WHERE x.cadencia_id = i.cadencia_id)::int`

const inscricaoFrom = ` FROM crm_cadencia_inscricoes i
	JOIN crm_cadencias c ON c.id = i.cadencia_id
	JOIN funcionarios fu ON fu.id = i.vendedor_id
	LEFT JOIN pessoas pe ON pe.id = i.pessoa_id
	LEFT JOIN prospeccoes pr ON pr.id = i.prospeccao_id
	LEFT JOIN crm_oportunidades o ON o.id = i.oportunidade_id
	LEFT JOIN LATERAL (SELECT x.ordem, x.dias_depois, x.tipo, x.titulo, x.texto FROM crm_cadencia_passos x
		WHERE x.cadencia_id = i.cadencia_id AND x.ordem >= i.passo_atual AND i.situacao = 'ativa' ORDER BY x.ordem LIMIT 1) p ON true`

// linhaInscricao é a inscrição como vem do banco: a parte que não sai na resposta (nome puro e telefone) serve ao texto proposto.
type linhaInscricao struct {
	InscricaoCadencia
	nome, fone string
	proximo    *string
}

func lerInscricao(r pgx.Row, hoje string) (linhaInscricao, error) {
	var l linhaInscricao
	var contato string
	var ordem, dias *int
	var tipo, titulo, texto *string
	var totalPassos int
	if err := r.Scan(&l.ID, &l.CadenciaID, &l.Cadencia, &l.ClienteID, &l.ProspeccaoID, &l.OportunidadeID, &contato, &l.nome, &l.fone,
		&l.VendedorID, &l.Vendedor, &l.IniciadaEm, &l.Situacao, &l.MotivoParada, &l.Feitos, &l.Pulados, &l.CriadaEm,
		&ordem, &dias, &tipo, &titulo, &texto, &l.proximo, &totalPassos); err != nil {
		return l, err
	}
	l.Contato = contato
	switch {
	case l.OportunidadeID != nil:
		l.Alvo = "oportunidade"
	case l.ProspeccaoID != nil:
		l.Alvo = "prospeccao"
	default:
		l.Alvo = "cliente"
	}
	if ordem != nil && l.proximo != nil {
		l.Passo = &PassoPendente{Ordem: *ordem, Total: totalPassos, DiasDepois: *dias, Tipo: *tipo, Titulo: *titulo, Texto: *texto, Dia: *l.proximo, Atrasado: *l.proximo < hoje}
	}
	return l, nil
}

// primeiroNome: «Maria da Silva» → «Maria» (o {nome} do texto proposto).
func primeiroNome(nome string) string {
	if f := strings.Fields(nome); len(f) > 0 {
		return f[0]
	}
	return ""
}

// envioDe diz se o passo de mensagem pode ser confirmado pelo vendedor: canal ligado e consentimento vigente do contato.
func envioDe(ctx context.Context, tx pgx.Tx, canalAtivo bool, l linhaInscricao) *EnvioProposto {
	if l.Passo == nil || l.Passo.Tipo != PassoMensagem {
		return nil
	}
	nao := func(motivo string) *EnvioProposto { return &EnvioProposto{Motivo: motivo} }
	if !canalAtivo {
		return nao("O canal de WhatsApp não está ligado.")
	}
	contato, err := mensageria.NormalizarContato(mensageria.CanalWhatsApp, l.fone)
	if err != nil {
		return nao("O contato não tem um telefone válido para WhatsApp.")
	}
	ok, err := mensageria.ConsentimentoVigente(ctx, tx, mensageria.CanalWhatsApp, contato)
	if err != nil || !ok {
		return nao("Sem consentimento do contato para receber WhatsApp.")
	}
	return &EnvioProposto{Oferecido: true, Texto: strings.ReplaceAll(l.Passo.Texto, "{nome}", primeiroNome(l.nome))}
}

// canalAtivo: a empresa tem o WhatsApp ligado (consulta fora da transação de quem chama).
func (s *Service) canalAtivo(ctx context.Context) bool {
	if s.msg == nil {
		return false
	}
	ok, err := s.msg.CanalAtivo(ctx, mensageria.CanalWhatsApp)
	return err == nil && ok
}

// escopoVendedor: nil para quem lê tudo (rotas.ver ou rotas.editar); o vendedor comum vê só o próprio cadastro de funcionário.
func escopoVendedor(ctx context.Context, tx pgx.Tx) (*uuid.UUID, error) {
	if gestorCRM(ctx, tx) {
		return nil, nil
	}
	own, _, err := vendedorDoPrincipal(ctx, tx)
	if err != nil {
		return nil, err
	}
	return &own, nil
}

// inscricaoVisivel lê uma inscrição que o chamador pode ver (o vendedor só enxerga as dele; as de outro viram «não encontrada»).
func (s *Service) inscricaoVisivel(ctx context.Context, tx pgx.Tx, id uuid.UUID, canalAtivo bool) (InscricaoCadencia, linhaInscricao, error) {
	l, err := lerInscricao(tx.QueryRow(ctx, `SELECT `+inscricaoCols+inscricaoFrom+` WHERE i.id = $1`, id), s.hoje())
	if err == pgx.ErrNoRows {
		return InscricaoCadencia{}, l, apperr.NotFound("Inscrição")
	}
	if err != nil {
		return InscricaoCadencia{}, l, err
	}
	vend, err := escopoVendedor(ctx, tx)
	if err != nil {
		return InscricaoCadencia{}, l, err
	}
	if vend != nil && l.VendedorID != *vend {
		return InscricaoCadencia{}, l, apperr.NotFound("Inscrição")
	}
	l.Envio = envioDe(ctx, tx, canalAtivo, l)
	return l.InscricaoCadencia, l, nil
}

// podeMexerInscricao: o vendedor da inscrição (rotas.visitar) ou quem tem rotas.editar.
func podeMexerInscricao(ctx context.Context, tx pgx.Tx, vendedor uuid.UUID) error {
	if perms.Has(ctx, PermEditar) {
		return nil
	}
	if perms.Has(ctx, PermVisitar) {
		if own, _, err := vendedorDoPrincipal(ctx, tx); err == nil && own == vendedor {
			return nil
		}
	}
	return apperr.Forbidden("Só o vendedor da inscrição (ou quem edita as rotas) pode mexer nela.")
}

// ListarInscricoes lista as inscrições (o vendedor vê só as dele), com o passo pendente e, no passo de mensagem, se o envio é oferecido.
func (s *Service) ListarInscricoes(ctx context.Context, fl FiltroInscricoes) (PaginaInscricoes, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return PaginaInscricoes{}, err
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
	cad, cli, pro, opo, vend := uid("cadencia_id", fl.CadenciaID), uid("cliente_id", fl.ClienteID), uid("prospeccao_id", fl.ProspeccaoID), uid("oportunidade_id", fl.OportunidadeID), uid("vendedor_id", fl.VendedorID)
	if err := f.Err(); err != nil {
		return PaginaInscricoes{}, err
	}
	situacao := fl.Situacao
	if situacao == "" {
		situacao = "ativa"
	}
	jan := db.NovaJanela(fl.Page, fl.PerPage, 50, 200)
	out := PaginaInscricoes{Items: []InscricaoCadencia{}, Page: jan.Page, PerPage: jan.Per}
	canal := s.canalAtivo(ctx)
	hoje := s.hoje()
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		own, err := escopoVendedor(ctx, tx)
		if err != nil {
			return err
		}
		if own != nil {
			vend = own
		}
		limite, argsJ := jan.SQLParam(7)
		rows, err := tx.Query(ctx, `SELECT `+inscricaoCols+`, count(*) OVER ()`+inscricaoFrom+`
			WHERE ($1 = 'todas' OR i.situacao = $1) AND ($2::uuid IS NULL OR i.cadencia_id = $2) AND ($3::uuid IS NULL OR i.pessoa_id = $3)
			  AND ($4::uuid IS NULL OR i.prospeccao_id = $4) AND ($5::uuid IS NULL OR i.oportunidade_id = $5) AND ($6::uuid IS NULL OR i.vendedor_id = $6)
			ORDER BY (i.situacao = 'ativa') DESC, i.proximo_em NULLS LAST, i.criada_em DESC, i.id`+limite,
			append([]any{situacao, cad, cli, pro, opo, vend}, argsJ...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		var linhas []linhaInscricao
		for rows.Next() {
			l, err := scanLinhaComTotal(rows, hoje, &out.Total)
			if err != nil {
				return err
			}
			linhas = append(linhas, l)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		for _, l := range linhas {
			l.Envio = envioDe(ctx, tx, canal, l)
			out.Items = append(out.Items, l.InscricaoCadencia)
		}
		return nil
	})
	return out, err
}

// scanLinhaComTotal lê uma linha de inscricaoCols seguida de count(*) OVER ().
func scanLinhaComTotal(rows pgx.Rows, hoje string, total *int) (linhaInscricao, error) {
	return lerInscricao(&linhaTotal{rows: rows, total: total}, hoje)
}

// linhaTotal adapta a linha com o total no fim ao pgx.Row das colunas da inscrição.
type linhaTotal struct {
	rows  pgx.Rows
	total *int
}

func (r *linhaTotal) Scan(dest ...any) error { return r.rows.Scan(append(dest, r.total)...) }

// Inscrever aplica uma cadência a um cliente, a uma prospecção ou a uma oportunidade. Repetir a mesma inscrição ativa devolve a que já existe.
func (s *Service) Inscrever(ctx context.Context, in InscreverInput) (InscricaoCadencia, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermEditar); err != nil {
		return InscricaoCadencia{}, err
	}
	f := apperr.Fields{}
	alvos := 0
	for _, ok := range []bool{in.ClienteID != nil, in.ProspeccaoID != nil, in.OportunidadeID != nil} {
		if ok {
			alvos++
		}
	}
	if alvos != 1 {
		f.Add("cliente_id", "Informe um só destino: cliente, prospecção ou oportunidade.")
	}
	hoje := s.hoje()
	inicio := hoje
	if in.Inicio != "" {
		if _, ok := br.ParseData(f, "inicio", in.Inicio); ok {
			inicio = in.Inicio
		}
	}
	if err := f.Err(); err != nil {
		return InscricaoCadencia{}, err
	}
	canal := s.canalAtivo(ctx)
	var out InscricaoCadencia
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		cad, err := cadenciaPorID(ctx, tx, in.CadenciaID)
		if err != nil {
			return err
		}
		if !cad.Ativa {
			return apperr.InvalidMsg("A cadência está desativada e não recebe inscrições novas.")
		}
		if len(cad.Passos) == 0 {
			return apperr.InvalidMsg("A cadência não tem passos.")
		}
		var pessoa, prosp, oport *uuid.UUID
		var vend uuid.UUID
		alvo := ""
		switch {
		case in.ClienteID != nil:
			alvo = "cliente"
			if err := clienteDoVendedor(ctx, tx, *in.ClienteID, false); err != nil {
				return err
			}
			if err := confere(ctx, tx, f, "cliente_id", "clientes", *in.ClienteID); err != nil {
				return err
			}
			if err := f.Err(); err != nil {
				return err
			}
			pessoa = in.ClienteID
			if vend, err = vendedorDaOportunidade(ctx, tx, in.VendedorID, *in.ClienteID); err != nil {
				return err
			}
		case in.OportunidadeID != nil:
			alvo = "oportunidade"
			o, err := oportPorID(ctx, tx, *in.OportunidadeID)
			if err != nil {
				return err
			}
			if o.EtapaTipo != "aberta" {
				return apperr.InvalidMsg("A oportunidade já foi fechada.")
			}
			if in.VendedorID != nil && *in.VendedorID != o.VendedorID {
				return apperr.Invalid(map[string]string{"vendedor_id": "A cadência da oportunidade é do vendedor dela."})
			}
			pessoa, oport, vend = &o.ClienteID, in.OportunidadeID, o.VendedorID
		default:
			alvo = "prospeccao"
			var dono *uuid.UUID
			var fechada bool
			err := tx.QueryRow(ctx, `SELECT vendedor_id, cliente_id IS NOT NULL OR sem_interesse FROM prospeccoes WHERE id = $1`, *in.ProspeccaoID).Scan(&dono, &fechada)
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Prospecção")
			}
			if err != nil {
				return err
			}
			if !gestorCRM(ctx, tx) {
				own, _, e := vendedorDoPrincipal(ctx, tx)
				if e != nil {
					return e
				}
				if dono == nil || *dono != own {
					return apperr.NotFound("Prospecção")
				}
			}
			if fechada {
				return apperr.InvalidMsg("A prospecção já foi convertida ou marcada sem interesse.")
			}
			prosp = in.ProspeccaoID
			switch {
			case in.VendedorID != nil:
				if vend, _, err = alvoVendedor(ctx, tx, *in.VendedorID, true); err != nil {
					return err
				}
			case dono != nil:
				vend = *dono
			default:
				if vend, _, err = vendedorDoPrincipal(ctx, tx); err != nil {
					return apperr.InvalidMsg("A prospecção não tem vendedor. Informe o vendedor da cadência.")
				}
			}
		}
		if cad.Alvo != "todos" && cad.Alvo != alvo {
			return apperr.Invalid(map[string]string{"cadencia_id": "Esta cadência não serve a este destino."})
		}
		primeiro := cad.Passos[0]
		var id uuid.UUID
		err = tx.QueryRow(ctx, `INSERT INTO crm_cadencia_inscricoes (cadencia_id, pessoa_id, prospeccao_id, oportunidade_id, vendedor_id, iniciada_em, passo_atual, proximo_em, created_by)
			VALUES ($1, $2, $3, $4, $5, $6::date, $7, $6::date + $8::int, $9) ON CONFLICT DO NOTHING RETURNING id`,
			cad.ID, pessoa, prosp, oport, vend, inicio, primeiro.Ordem, primeiro.DiasDepois, num.UUIDOuNil(authctx.Atual(ctx).AtorID())).Scan(&id)
		if err == pgx.ErrNoRows { // já existe uma inscrição ativa igual: devolve a mesma
			err = tx.QueryRow(ctx, `SELECT id FROM crm_cadencia_inscricoes WHERE cadencia_id = $1 AND situacao = 'ativa'
				AND pessoa_id IS NOT DISTINCT FROM $2 AND prospeccao_id IS NOT DISTINCT FROM $3 AND oportunidade_id IS NOT DISTINCT FROM $4`, cad.ID, pessoa, prosp, oport).Scan(&id)
		} else if err == nil {
			err = audit.Log(ctx, tx, "crm_cadencia_inscricoes", id, "inscrever", map[string]any{"cadencia": cad.Nome, "alvo": alvo, "inicio": inicio})
		}
		if err != nil {
			return err
		}
		out, _, err = s.inscricaoVisivel(ctx, tx, id, canal)
		return err
	})
	return out, err
}

// avancarInscricao fecha o passo pendente (feito ou pulado) e leva a inscrição ao passo seguinte, no dia certo (o D+n do modelo, mas nunca antes
// de hoje) ou, sem passo seguinte, a «concluida». Com ordemEsperada diferente de zero só age se o passo pendente ainda for esse (confirmação
// repetida, rodada concorrente da rotina); devolve se mudou a inscrição.
func avancarInscricao(ctx context.Context, tx pgx.Tx, id uuid.UUID, feito bool, hoje string, ordemEsperada int) (bool, error) {
	var cad uuid.UUID
	var atual int
	err := tx.QueryRow(ctx, `SELECT cadencia_id, passo_atual FROM crm_cadencia_inscricoes WHERE id = $1 AND situacao = 'ativa' FOR UPDATE`, id).Scan(&cad, &atual)
	if err == pgx.ErrNoRows {
		return false, apperr.Conflict("A inscrição não está ativa.")
	}
	if err != nil {
		return false, err
	}
	var pendente *int
	if err := tx.QueryRow(ctx, `SELECT min(ordem) FROM crm_cadencia_passos WHERE cadencia_id = $1 AND ordem >= $2`, cad, atual).Scan(&pendente); err != nil {
		return false, err
	}
	if ordemEsperada != 0 && (pendente == nil || *pendente != ordemEsperada) {
		return false, nil
	}
	feitos, pulados := 0, 0
	if feito {
		feitos = 1
	} else {
		pulados = 1
	}
	if pendente == nil {
		_, err = tx.Exec(ctx, `UPDATE crm_cadencia_inscricoes SET situacao = 'concluida', proximo_em = NULL, encerrada_em = now() WHERE id = $1`, id)
		return err == nil, err
	}
	var prox, dias int
	err = tx.QueryRow(ctx, `SELECT ordem, dias_depois FROM crm_cadencia_passos WHERE cadencia_id = $1 AND ordem > $2 ORDER BY ordem LIMIT 1`, cad, *pendente).Scan(&prox, &dias)
	if err == pgx.ErrNoRows {
		_, err = tx.Exec(ctx, `UPDATE crm_cadencia_inscricoes SET situacao = 'concluida', proximo_em = NULL, encerrada_em = now(), passo_atual = $2,
			feitos = feitos + $3, pulados = pulados + $4 WHERE id = $1`, id, *pendente+1, feitos, pulados)
		return err == nil, err
	}
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, `UPDATE crm_cadencia_inscricoes SET passo_atual = $2, proximo_em = greatest(iniciada_em + $3::int, $4::date),
		feitos = feitos + $5, pulados = pulados + $6 WHERE id = $1`, id, prox, dias, hoje, feitos, pulados)
	return err == nil, err
}

// agirNoPasso é o miolo de «feito», «pular» e «parar»: confere quem pode, roda a ação e devolve a inscrição como ficou.
func (s *Service) agirNoPasso(ctx context.Context, id uuid.UUID, acao string, fn func(tx pgx.Tx, hoje string) error) (InscricaoCadencia, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermEditar); err != nil {
		return InscricaoCadencia{}, err
	}
	canal := s.canalAtivo(ctx)
	var out InscricaoCadencia
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		ins, _, err := s.inscricaoVisivel(ctx, tx, id, canal)
		if err != nil {
			return err
		}
		if err := podeMexerInscricao(ctx, tx, ins.VendedorID); err != nil {
			return err
		}
		if ins.Situacao != "ativa" {
			return apperr.Conflict("A inscrição não está ativa.")
		}
		if err := fn(tx, s.hoje()); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "crm_cadencia_inscricoes", id, acao, map[string]any{"cadencia": ins.Cadencia, "passo": ins.Passo.Ordem}); err != nil {
			return err
		}
		out, _, err = s.inscricaoVisivel(ctx, tx, id, canal)
		return err
	})
	return out, err
}

// ConcluirPasso marca o passo pendente como feito (ligou, visitou…) e leva a inscrição ao seguinte.
func (s *Service) ConcluirPasso(ctx context.Context, id uuid.UUID) (InscricaoCadencia, error) {
	return s.agirNoPasso(ctx, id, "passo_feito", func(tx pgx.Tx, hoje string) error {
		_, err := avancarInscricao(ctx, tx, id, true, hoje, 0)
		return err
	})
}

// PularPasso deixa o passo pendente de lado (não vai fazer) e leva a inscrição ao seguinte.
func (s *Service) PularPasso(ctx context.Context, id uuid.UUID) (InscricaoCadencia, error) {
	return s.agirNoPasso(ctx, id, "passo_pulado", func(tx pgx.Tx, hoje string) error {
		_, err := avancarInscricao(ctx, tx, id, false, hoje, 0)
		return err
	})
}

// PararInscricao encerra a cadência a pedido do vendedor («parar» manual).
func (s *Service) PararInscricao(ctx context.Context, id uuid.UUID, in PararInscricaoInput) (InscricaoCadencia, error) {
	return s.agirNoPasso(ctx, id, "parar", func(tx pgx.Tx, _ string) error {
		_, err := tx.Exec(ctx, `UPDATE crm_cadencia_inscricoes SET situacao = 'parada', motivo_parada = $2, proximo_em = NULL, encerrada_em = now() WHERE id = $1 AND situacao = 'ativa'`, id, ParadaManual)
		if err == nil && strings.TrimSpace(in.Nota) != "" {
			err = audit.Log(ctx, tx, "crm_cadencia_inscricoes", id, "parar_nota", map[string]any{"nota": strings.TrimSpace(in.Nota)})
		}
		return err
	})
}

// EnviarPasso é a confirmação do vendedor no passo de mensagem: enfileira o WhatsApp (mensageria da CH) e leva a inscrição ao passo seguinte.
// Sem consentimento do contato, sem canal ligado ou com outro tipo de passo, nada é enfileirado.
func (s *Service) EnviarPasso(ctx context.Context, id uuid.UUID, in EnviarPassoInput) (InscricaoCadencia, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermEditar); err != nil {
		return InscricaoCadencia{}, err
	}
	if s.msg == nil {
		return InscricaoCadencia{}, apperr.Conflict("O WhatsApp não está disponível nesta empresa.")
	}
	canal := s.canalAtivo(ctx)
	var ins InscricaoCadencia
	var l linhaInscricao
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		ins, l, err = s.inscricaoVisivel(ctx, tx, id, canal)
		if err != nil {
			return err
		}
		return podeMexerInscricao(ctx, tx, ins.VendedorID)
	}); err != nil {
		return InscricaoCadencia{}, err
	}
	if ins.Situacao != "ativa" || ins.Passo == nil {
		return InscricaoCadencia{}, apperr.Conflict("A inscrição não está ativa.")
	}
	if ins.Passo.Tipo != PassoMensagem {
		return InscricaoCadencia{}, apperr.InvalidMsg("O passo pendente não é uma mensagem.")
	}
	if l.Envio == nil || !l.Envio.Oferecido {
		motivo := "O envio não é oferecido."
		if l.Envio != nil && l.Envio.Motivo != "" {
			motivo = l.Envio.Motivo
		}
		return InscricaoCadencia{}, apperr.Conflict(motivo)
	}
	texto := strings.TrimSpace(in.Texto)
	if texto == "" {
		texto = l.Envio.Texto
	}
	if len([]rune(texto)) > 1500 {
		return InscricaoCadencia{}, apperr.Invalid(map[string]string{"texto": "A mensagem pode ter até 1500 caracteres."})
	}
	fila, err := s.msg.Enfileirar(ctx, mensageria.Entrada{Canal: mensageria.CanalWhatsApp, Finalidade: mensageria.FinalidadeCliente, Destino: l.fone, Texto: texto,
		Chave: fmt.Sprintf("cadencia:%s:%d", id, ins.Passo.Ordem), Origem: "cadencia", OrigemID: &id, Nome: l.nome, PessoaID: ins.ClienteID})
	if err != nil {
		return InscricaoCadencia{}, err
	}
	// o consentimento é conferido de novo na fila: se foi revogado entre a conferência e agora, a mensagem fica «bloqueada» e o passo segue pendente
	if fila.Estado == mensageria.EstadoBloqueada {
		return InscricaoCadencia{}, apperr.Conflict("Sem consentimento do contato para receber WhatsApp.")
	}
	var out InscricaoCadencia
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		// o passo só avança se ainda for o mesmo: a confirmação repetida não pula passo (a fila já ignora a mensagem repetida pela chave)
		agiu, err := avancarInscricao(ctx, tx, id, true, s.hoje(), ins.Passo.Ordem)
		if err != nil {
			return err
		}
		if agiu {
			if err := audit.Log(ctx, tx, "crm_cadencia_inscricoes", id, "mensagem_confirmada", map[string]any{"cadencia": ins.Cadencia, "passo": ins.Passo.Ordem}); err != nil {
				return err
			}
		}
		out, _, err = s.inscricaoVisivel(ctx, tx, id, canal)
		return err
	})
	return out, err
}
