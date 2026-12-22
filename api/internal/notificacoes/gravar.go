package notificacoes

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	pt "nitrous/api/internal/platform/texto"
)

// NovoAviso é um aviso do sino que não nasce de um evento do despachante: o job de um módulo o grava na transação dele.
type NovoAviso struct {
	UserID   uuid.UUID
	EventoID uuid.UUID // com UserID, a chave que impede o aviso repetido (UNIQUE user_id, evento_id)
	Tipo     string    // chave do catálogo de tipos de aviso (a categoria, a importância e a permissão vêm de lá)
	Titulo   string
	Texto    string
	Link     string
	LojaID   *uuid.UUID
	Quando   time.Time // zero = o now() do banco

	// Opções para quem já tinha regra própria; o padrão é o do catálogo.
	Categoria    string // vazio = a do catálogo
	Importancia  string // vazio = a do catálogo
	SemPermissao bool   // não confere a permissão do tipo (o chamador antigo não conferia, ou a pessoa perdeu o acesso de propósito)
	SoSino       bool   // não marca o e-mail «na hora»: o aviso é sobre o próprio envio de e-mail, que não está saindo
}

// sqlInserirAviso é o único INSERT em notificacoes fora das migrations e dos testes (a guarda TestNenhumInsertAvulsoEmNotificacoes cobra).
const sqlInserirAviso = `INSERT INTO notificacoes (id, tenant_id, user_id, evento_id, aviso, categoria, importancia, titulo, texto, link, loja_id, ocorrida_em)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, coalesce($11, now())) ON CONFLICT (user_id, evento_id) DO NOTHING`

// argsAviso monta os parâmetros de sqlInserirAviso; categoria e importância vazias vêm do catálogo.
func argsAviso(n NovoAviso, a TipoAviso) []any {
	cat, imp := n.Categoria, n.Importancia
	if cat == "" {
		cat = a.Categoria
	}
	if imp == "" {
		imp = a.Importancia
	}
	var quando any
	if !n.Quando.IsZero() {
		quando = n.Quando
	}
	return []any{uuid.Must(uuid.NewV7()), n.UserID, n.EventoID, n.Tipo, cat, imp, pt.Reticencias(n.Titulo, maxTitulo), pt.Reticencias(n.Texto, maxTexto), n.Link, n.LojaID, quando}
}

// GravarAvisosLoteTx grava o mesmo aviso (n sem UserID) para cada pessoa de quem, em lote, na transação aberta; quem já tinha o aviso
// do fato não entra. Não confere permissão nem preferência: quem chama já escolheu os destinatários (destinatarios() ou o comunicado).
// Devolve as pessoas que ganharam um aviso novo, para o push não sair duas vezes numa entrega repetida; marca o e-mail «na hora» (NOT-04).
func GravarAvisosLoteTx(ctx context.Context, tx pgx.Tx, quem []uuid.UUID, n NovoAviso) ([]uuid.UUID, error) {
	a, _ := aviso(n.Tipo)
	b := &pgx.Batch{}
	for _, u := range quem {
		n.UserID = u
		b.Queue(sqlInserirAviso, argsAviso(n, a)...)
	}
	r := tx.SendBatch(ctx, b)
	var gravados []uuid.UUID
	for _, u := range quem {
		tag, err := r.Exec()
		if err != nil {
			_ = r.Close()
			return nil, err
		}
		if tag.RowsAffected() > 0 {
			gravados = append(gravados, u)
		}
	}
	if err := r.Close(); err != nil {
		return nil, err
	}
	return gravados, marcarEmailNaHoraTx(ctx, tx, n.EventoID, n.Tipo, gravados)
}

// GravarAvisoTx grava o aviso para uma pessoa, na transação aberta, e devolve se gravou. Não grava (sem erro) quando a pessoa está
// inativa, o grupo dela não tem a permissão do tipo, ela desligou o sino do tipo (os críticos não se desligam) ou o aviso já existe.
func GravarAvisoTx(ctx context.Context, tx pgx.Tx, n NovoAviso) (bool, error) {
	a, ok := aviso(n.Tipo)
	if !ok {
		return false, nil
	}
	var perms []string
	err := tx.QueryRow(ctx, `SELECT g.permissoes FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.id = $1 AND u.ativo`, n.UserID).Scan(&perms)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !n.SemPermissao && !pode(authctx.Principal{Perms: perms}, a.Permissao) {
		return false, nil
	}
	if !a.Critico {
		var ligado bool
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT sino FROM notificacao_preferencias WHERE user_id = $1 AND aviso = $2), $3)`, n.UserID, n.Tipo, sinoPadrao(n.Tipo)).Scan(&ligado); err != nil {
			return false, err
		}
		if !ligado {
			return false, nil
		}
	}
	tag, err := tx.Exec(ctx, sqlInserirAviso, argsAviso(n, a)...)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	if n.SoSino {
		return true, nil
	}
	return true, marcarEmailNaHoraTx(ctx, tx, n.EventoID, n.Tipo, []uuid.UUID{n.UserID})
}

// marcarEmailNaHoraTx é a única marcação NOT-04: entre os avisos recém-gravados do fato, quem escolheu «na hora» para o tipo tem o
// aviso marcado como e-mail por enviar; o job o envia depois do commit. Serve à gravação única e ao lote do consumidor de eventos.
func marcarEmailNaHoraTx(ctx context.Context, tx pgx.Tx, evento uuid.UUID, tipo string, quem []uuid.UUID) error {
	if len(quem) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE notificacoes n SET email_pendente = true WHERE n.evento_id = $1 AND n.user_id = ANY($3)
		AND EXISTS (SELECT 1 FROM notificacao_preferencias p WHERE p.user_id = n.user_id AND p.aviso = $2 AND p.email = 'na_hora')`, evento, tipo, quem)
	return err
}

// PodeReceberTx diz se a pessoa receberia agora um aviso do tipo nesta loja (nil: sem loja): ativa, com a permissão do tipo, com acesso
// à loja e sem o sino do tipo desligado. É a mesma escolha de destinatários dos avisos; serve a quem manda o mesmo aviso por fora do ERP.
func PodeReceberTx(ctx context.Context, tx pgx.Tx, user uuid.UUID, tipo string, loja *uuid.UUID) (bool, error) {
	a, ok := aviso(tipo)
	if !ok {
		return false, nil
	}
	quem, err := destinatarios(ctx, tx, pronto{aviso: tipo, loja: loja, perm: a.Permissao, so: []uuid.UUID{user}}, a)
	return len(quem) > 0, err
}

// AvisarLojaTx grava o aviso, na transação aberta, para quem o recebe numa loja: pessoas ativas com a permissão do tipo, com acesso à loja
// (quem tem «*» acessa todas) e com o sino do tipo ligado. Passa por GravarAvisoTx (a gravação única) e devolve quantas pessoas receberam.
// n.UserID é ignorado; n.EventoID identifica o fato (o mesmo fato não avisa a mesma pessoa duas vezes).
func AvisarLojaTx(ctx context.Context, tx pgx.Tx, loja uuid.UUID, n NovoAviso) (int, error) {
	n.LojaID = &loja
	return avisarTx(ctx, tx, n)
}

// AvisarEmpresa é o AvisarLojaTx do fato que não é de loja nenhuma (CON-09: o envio de e-mails da empresa parou), na transação dele e
// sem passar pelo despachante de eventos: a falha do envio não pode depender do próprio envio. n.UserID e n.LojaID são ignorados.
func (s *Service) AvisarEmpresa(ctx context.Context, n NovoAviso) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := AvisarEmpresaTx(ctx, tx, n)
		return err
	})
}

// AvisarEmpresaTx é o AvisarEmpresa na transação de quem chama (CH-IA: o aviso «conversa precisa de atendente» nasce junto da mudança
// de estado da conversa). Devolve quantas pessoas receberam. n.UserID e n.LojaID são ignorados.
func AvisarEmpresaTx(ctx context.Context, tx pgx.Tx, n NovoAviso) (int, error) {
	n.LojaID = nil
	return avisarTx(ctx, tx, n)
}

// avisarTx grava o aviso para cada destinatário do tipo, na loja de n.LojaID (nil = a empresa toda).
func avisarTx(ctx context.Context, tx pgx.Tx, n NovoAviso) (int, error) {
	a, ok := aviso(n.Tipo)
	if !ok {
		return 0, nil
	}
	quem, err := destinatarios(ctx, tx, pronto{aviso: n.Tipo, loja: n.LojaID, perm: a.Permissao}, a)
	if err != nil {
		return 0, err
	}
	enviados := 0
	for _, u := range quem {
		n.UserID = u
		gravou, err := GravarAvisoTx(ctx, tx, n)
		if err != nil {
			return enviados, err
		}
		if gravou {
			enviados++
		}
	}
	return enviados, nil
}

// ResolverAvisosTx marca como lido o aviso de um fato (tipo + EventoID) para todo mundo: o fato deixou de pedir atenção (a transferência
// foi recebida, por exemplo). Quem já tinha lido mantém a hora da leitura.
func ResolverAvisosTx(ctx context.Context, tx pgx.Tx, tipo string, eventoID uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE notificacoes SET lida_em = now() WHERE aviso = $1 AND evento_id = $2 AND lida_em IS NULL`, tipo, eventoID)
	return err
}
