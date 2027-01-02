package correio

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
)

// As operações de leitura e de administração que o console usa. As que gravam recebem a transação de quem chama, para a
// ação do dono e a sua auditoria entrarem juntas; os arquivos só saem do armazenamento depois do commit (RemoverArquivos).

const colunasConversa = `c.id, c.caixa, c.participante, c.participante_nome, c.assunto, c.estado, c.empresa_id, c.chamado_id,
	(SELECT count(*) FROM plataforma_correio_mensagens m WHERE m.conversa_id = c.id),
	(SELECT count(*) FROM plataforma_correio_anexos a JOIN plataforma_correio_mensagens m ON m.id = a.mensagem_id WHERE m.conversa_id = c.id),
	c.ultima_mensagem_em`

func lerConversa(row pgx.CollectableRow) (CorreioConversa, error) {
	var c CorreioConversa
	err := row.Scan(&c.ID, &c.Caixa, &c.Participante, &c.ParticipanteNome, &c.Assunto, &c.Estado, &c.EmpresaID, &c.ChamadoID, &c.Mensagens, &c.Anexos, &c.UltimaMensagemEm)
	return c, err
}

// Conversas lista as conversas, da mais recente para a mais antiga.
func (s *Service) Conversas(ctx context.Context, f Filtro) (CorreioPagina, error) {
	j := db.NovaJanela(f.Page, f.PerPage, 20, 100)
	var c db.Condicoes
	if f.Caixa != "" {
		c.Add("c.caixa = ?", f.Caixa)
	}
	if f.Estado != "" {
		c.Add("c.estado = ?", f.Estado)
	} else {
		c.Add("c.estado <> ?", Descartada)
		if f.SemArquivadas {
			c.Add("c.estado <> ?", Arquivada)
		}
	}
	if f.Enviadas {
		c.Add("EXISTS (SELECT 1 FROM plataforma_correio_mensagens m WHERE m.conversa_id = c.id AND m.sentido = ?)", SentidoSaida)
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		c.Add("(c.participante ILIKE ? OR c.participante_nome ILIKE ? OR c.assunto ILIKE ? OR EXISTS (SELECT 1 FROM plataforma_correio_mensagens m WHERE m.conversa_id = c.id AND m.texto ILIKE ?))", db.Contem(texto.Limitar(q, 200)))
	}
	out := CorreioPagina{Items: []CorreioConversa{}, Page: j.Page, PerPage: j.Per}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		de := `FROM plataforma_correio_conversas c ` + c.Clausula()
		if err := tx.QueryRow(ctx, `SELECT count(*) `+de, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colunasConversa+` `+de+` ORDER BY c.ultima_mensagem_em DESC, c.id DESC`+j.SQL(), c.Args...)
		if err != nil {
			return err
		}
		itens, err := pgx.CollectRows(rows, lerConversa)
		out.Items = append(out.Items, itens...)
		return err
	})
	return out, err
}

// NaoLidas conta as conversas novas por caixa.
func (s *Service) NaoLidas(ctx context.Context) (map[string]int, error) {
	out := map[string]int{}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT caixa, count(*) FROM plataforma_correio_conversas WHERE estado = $1 GROUP BY caixa`, Nova)
		if err != nil {
			return err
		}
		var caixa string
		var n int
		_, err = pgx.ForEachRow(rows, []any{&caixa, &n}, func() error { out[caixa] = n; return nil })
		return err
	})
	return out, err
}

// Conversa devolve uma conversa com as mensagens e os anexos. Não muda o estado: quem marca como lida é o chamador.
func (s *Service) Conversa(ctx context.Context, id uuid.UUID) (CorreioConversaDetalhe, error) {
	out := CorreioConversaDetalhe{Itens: []CorreioMensagem{}}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+colunasConversa+` FROM plataforma_correio_conversas c WHERE c.id = $1`, id)
		if err != nil {
			return err
		}
		if out.Conversa, err = pgx.CollectExactlyOneRow(rows, lerConversa); err != nil {
			return naoAchou(err, "Conversa não encontrada.")
		}
		rows, err = tx.Query(ctx, `SELECT id, sentido, message_id, in_reply_to, referencias, de, de_nome, para, cc, reply_to, assunto, texto, leitura,
			dmarc, spf, dkim, tamanho, estado_envio, recebida_em FROM plataforma_correio_mensagens WHERE conversa_id = $1 ORDER BY recebida_em, id`, id)
		if err != nil {
			return err
		}
		out.Itens, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (CorreioMensagem, error) {
			m := CorreioMensagem{Anexos: []CorreioAnexo{}}
			err := row.Scan(&m.ID, &m.Sentido, &m.MessageID, &m.InReplyTo, &m.Referencias, &m.De, &m.DeNome, &m.Para, &m.Cc, &m.ReplyTo, &m.Assunto, &m.Texto,
				&m.Leitura, &m.DMARC, &m.SPF, &m.DKIM, &m.Tamanho, &m.EstadoEnvio, &m.RecebidaEm)
			return m, err
		})
		if err != nil {
			return err
		}
		posicao := map[uuid.UUID]int{}
		for i, m := range out.Itens {
			posicao[m.ID] = i
		}
		rows, err = tx.Query(ctx, `SELECT a.mensagem_id, a.id, a.nome, a.tipo, a.aviso, a.tamanho FROM plataforma_correio_anexos a
			JOIN plataforma_correio_mensagens m ON m.id = a.mensagem_id WHERE m.conversa_id = $1 ORDER BY a.id`, id)
		if err != nil {
			return err
		}
		var mensagem uuid.UUID
		var a CorreioAnexo
		_, err = pgx.ForEachRow(rows, []any{&mensagem, &a.ID, &a.Nome, &a.Tipo, &a.Aviso, &a.Tamanho}, func() error {
			i := posicao[mensagem]
			out.Itens[i].Anexos = append(out.Itens[i].Anexos, a)
			return nil
		})
		return err
	})
	return out, err
}

// Anexo devolve os dados e o conteúdo de um anexo. O download é sempre «attachment» (regra do console).
func (s *Service) Anexo(ctx context.Context, id uuid.UUID) (CorreioAnexo, []byte, error) {
	var a CorreioAnexo
	var chave string
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return naoAchou(tx.QueryRow(ctx, `SELECT id, nome, tipo, aviso, tamanho, chave FROM plataforma_correio_anexos WHERE id = $1`, id).
			Scan(&a.ID, &a.Nome, &a.Tipo, &a.Aviso, &a.Tamanho, &chave), "Anexo não encontrado.")
	})
	if err != nil {
		return a, nil, err
	}
	dados, err := s.st.Get(ctx, chave)
	return a, dados, err
}

// DefinirEstado muda o estado da conversa (nova, aberta, arquivada ou descartada); o prazo de retenção conta daqui.
func (s *Service) DefinirEstado(ctx context.Context, tx pgx.Tx, id uuid.UUID, estado string) error {
	t, err := tx.Exec(ctx, `UPDATE plataforma_correio_conversas SET estado = $2, estado_em = $3 WHERE id = $1`, id, estado, s.relogio())
	if err == nil && t.RowsAffected() == 0 {
		return naoAchou(pgx.ErrNoRows, "Conversa não encontrada.")
	}
	return err
}

// Excluir apaga a conversa, as mensagens e os anexos, e devolve as chaves dos arquivos para RemoverArquivos depois do commit.
func (s *Service) Excluir(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]string, error) {
	var chaves []string
	rows, err := tx.Query(ctx, `SELECT chave_bruto FROM plataforma_correio_mensagens WHERE conversa_id = $1 AND chave_bruto IS NOT NULL
		UNION ALL SELECT a.chave FROM plataforma_correio_anexos a JOIN plataforma_correio_mensagens m ON m.id = a.mensagem_id WHERE m.conversa_id = $1`, id)
	if err != nil {
		return nil, err
	}
	if chaves, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return nil, err
	}
	t, err := tx.Exec(ctx, `DELETE FROM plataforma_correio_conversas WHERE id = $1`, id)
	if err == nil && t.RowsAffected() == 0 {
		return nil, naoAchou(pgx.ErrNoRows, "Conversa não encontrada.")
	}
	return chaves, err
}

// RemoverArquivos apaga do armazenamento o que Excluir devolveu.
func (s *Service) RemoverArquivos(ctx context.Context, chaves []string) {
	ctx = context.WithoutCancel(ctx) // o pedido pode acabar antes; o arquivo não pode ficar órfão
	for _, c := range chaves {
		storage.Remover(ctx, s.st, c, "correio: excluir arquivo")
	}
}

// Enderecos lista os endereços cadastrados.
func (s *Service) Enderecos(ctx context.Context) ([]CorreioEndereco, error) {
	var out []CorreioEndereco
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, local, nome, ativo FROM plataforma_correio_enderecos ORDER BY criado_em, local`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (CorreioEndereco, error) {
			var e CorreioEndereco
			err := row.Scan(&e.ID, &e.Local, &e.Nome, &e.Ativo)
			e.Endereco = e.Local + "@" + s.cfg.Dominio
			return e, err
		})
		return err
	})
	return out, err
}

// Bloqueios lista os remetentes bloqueados.
func (s *Service) Bloqueios(ctx context.Context) ([]CorreioBloqueio, error) {
	var out []CorreioBloqueio
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, remetente, motivo, recusadas, ultima_recusa_em FROM plataforma_correio_bloqueios ORDER BY criado_em DESC, id`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (CorreioBloqueio, error) {
			var b CorreioBloqueio
			err := row.Scan(&b.ID, &b.Remetente, &b.Motivo, &b.Recusadas, &b.UltimaRecusaEm)
			return b, err
		})
		return err
	})
	return out, err
}

// Bloquear inclui um endereço («nome@dominio») ou um domínio («@dominio») na lista. Repetir não muda nada.
func (s *Service) Bloquear(ctx context.Context, tx pgx.Tx, remetente, motivo string) error {
	r := texto.NormalizarEmail(remetente)
	alvo := r
	if strings.HasPrefix(r, "@") { // o domínio inteiro vale se um endereço nele valeria
		alvo = "x" + r
	}
	if !texto.EmailValido(alvo) {
		return apperr.Invalid(apperr.Fields{"remetente": "Informe um e-mail ou um domínio no formato @dominio.com."})
	}
	_, err := tx.Exec(ctx, `INSERT INTO plataforma_correio_bloqueios (id, remetente, motivo, criado_em) VALUES ($1,$2,$3,$4) ON CONFLICT (remetente) DO NOTHING`,
		uuid.Must(uuid.NewV7()), r, texto.Limitar(strings.TrimSpace(motivo), 500), s.relogio())
	return err
}

// Desbloquear tira um remetente da lista.
func (s *Service) Desbloquear(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	t, err := tx.Exec(ctx, `DELETE FROM plataforma_correio_bloqueios WHERE id = $1`, id)
	if err == nil && t.RowsAffected() == 0 {
		return naoAchou(pgx.ErrNoRows, "Bloqueio não encontrado.")
	}
	return err
}

// Ocupacao é quanto o e-mail ocupa (conteúdos brutos, anexos e o texto no banco), em bytes, e o teto.
func (s *Service) Ocupacao(ctx context.Context) (usado, teto int64, err error) {
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		usado, err = ocupacao(ctx, tx)
		return err
	})
	return usado, s.cfg.TetoBytes, err
}

func ocupacao(ctx context.Context, tx pgx.Tx) (int64, error) {
	var n int64
	err := tx.QueryRow(ctx, `SELECT (SELECT coalesce(sum(bruto_bytes + octet_length(texto)), 0) FROM plataforma_correio_mensagens)::bigint +
		(SELECT coalesce(sum(tamanho), 0) FROM plataforma_correio_anexos)::bigint`).Scan(&n)
	return n, err
}

func naoAchou(err error, msg string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return &apperr.Error{Kind: apperr.KindNotFound, Msg: msg}
	}
	return err
}
