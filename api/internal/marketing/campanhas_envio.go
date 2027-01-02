package marketing

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

type AgendarCampanhaMarketing struct {
	Prioritaria  bool       `json:"prioritaria,omitempty" jsonschema:"true: prioridade de envio na fila"`
	AgendadaPara *time.Time `json:"agendada_para,omitempty" jsonschema:"data e hora do envio agendado (horário de Brasília)"`
	Versao       int        `json:"versao" minimum:"1" jsonschema:"versão lida no GET da promoção; reenviada para não sobrescrever alterações de outro usuário (409 se houve alteração)"`
}

func (s *Service) ConfigurarEnvio(sender mail.SenderPromocao, urlPublica string) {
	s.sender = sender
	s.urlPublica = strings.TrimRight(urlPublica, "/")
}

func conferirConteudo(c CampanhaMarketing) error {
	if c.LojaID == nil || strings.TrimSpace(c.Assunto) == "" || len(c.Blocos) == 0 {
		return apperr.InvalidMsg("Selecione a loja e preencha o assunto e o conteúdo da promoção.")
	}
	for _, b := range c.Blocos {
		switch b.Tipo {
		case "titulo", "texto", "botao":
			if strings.TrimSpace(b.Texto) == "" {
				return apperr.InvalidMsg("Preencha o texto dos blocos.")
			}
		case "imagem":
			if strings.TrimSpace(b.Alt) == "" || b.URL == "" {
				return apperr.InvalidMsg("Informe a imagem e seu texto alternativo.")
			}
		case "produtos":
			if len(b.Produtos) == 0 {
				return apperr.InvalidMsg("Selecione os produtos de cada bloco.")
			}
		}
	}
	return nil
}

func (s *Service) AgendarCampanha(ctx context.Context, id uuid.UUID, in AgendarCampanhaMarketing) (out CampanhaMarketing, err error) {
	if err = perms.Require(ctx, enviarPromocao); err != nil {
		return
	}
	if s.sender == nil || !s.sender.Ativo() {
		return out, apperr.Conflict("O envio de promoções da plataforma está indisponível.")
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := lerCampanha(tx.QueryRow(ctx, "SELECT "+colunasCampanha+" FROM mk_campanhas WHERE id=$1 FOR UPDATE", id))
		if err != nil {
			return err
		}
		if c.Situacao != "rascunho" && c.Situacao != "agendada" || c.Versao != in.Versao {
			return apperr.Conflict("A promoção foi alterada ou o envio já foi iniciado.")
		}
		if err := conferirConteudo(c); err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, *c.LojaID); err != nil {
			return err
		}
		if err := confereCondicoes(ctx, tx, c.Condicoes); err != nil {
			return err
		}
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		candidatos, err := candidatosComLojas(ctx, tx, c.CondicoesPublicoMarketing, lojas, restrito)
		if err != nil {
			return err
		}
		var funil ContagemPublicoMarketing
		if _, err := s.elegiveis(ctx, candidatos, &funil); err != nil {
			return err
		}
		out, err = lerCampanha(tx.QueryRow(ctx, `UPDATE mk_campanhas SET situacao='agendada',
			agendada_para=coalesce($2,now()),lojas_publico=$3,publico_restrito=$4,prioritaria=$5,publico_estimado=$6,versao=versao+1
			WHERE id=$1 RETURNING `+colunasCampanha, id, in.AgendadaPara, lojas, restrito, in.Prioritaria, funil.ForaDoBloqueio))
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "mk_campanha", id, "agendada", map[string]any{"publico_estimado": funil.ForaDoBloqueio})
	})
	return
}

func (s *Service) ControlarCampanha(ctx context.Context, id uuid.UUID, acao string) (out CampanhaMarketing, err error) {
	if err = perms.Require(ctx, enviarPromocao); err != nil {
		return
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := lerCampanha(tx.QueryRow(ctx, "SELECT "+colunasCampanha+" FROM mk_campanhas WHERE id=$1 FOR UPDATE", id))
		if err != nil {
			return err
		}
		if c.LojaID != nil {
			if err := perms.RequireLoja(ctx, tx, *c.LojaID); err != nil {
				return err
			}
		}
		destino := ""
		switch acao {
		case "pausar":
			if c.Situacao == "agendada" || c.Situacao == "enviando" {
				destino = "pausada"
			}
		case "retomar":
			if c.Situacao == "pausada" {
				destino = "enviando"
				if c.IniciadaEm == nil {
					destino = "agendada"
				}
			}
		case "cancelar":
			if c.Situacao == "enviando" || c.Situacao == "pausada" || c.Situacao == "agendada" {
				destino = "cancelada"
			}
		}
		if destino == "" {
			return apperr.Conflict("A situação atual não permite esta ação.")
		}
		out, err = lerCampanha(tx.QueryRow(ctx, `UPDATE mk_campanhas SET situacao=$2,pausa_motivo='',versao=versao+1,
			concluida_em=CASE WHEN $2='cancelada' THEN now() ELSE concluida_em END WHERE id=$1 RETURNING `+colunasCampanha, id, destino))
		if err != nil {
			return err
		}
		registrada := "pausada"
		switch acao {
		case "retomar":
			registrada = "retomada"
		case "cancelar":
			registrada = "cancelada"
		}
		return audit.Log(ctx, tx, "mk_campanha", id, registrada, nil)
	})
	return
}

type DuplicarCampanhaMarketing struct {
	SoQuemNaoAbriu bool `json:"so_quem_nao_abriu"`
}

func (s *Service) DuplicarCampanha(ctx context.Context, id uuid.UUID, in DuplicarCampanhaMarketing) (out CampanhaMarketing, err error) {
	if err = perms.Require(ctx, editarPublico); err != nil {
		return
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := campanhaPorID(ctx, tx, id)
		if err != nil {
			return err
		}
		if c.LojaID != nil {
			if err := perms.RequireLoja(ctx, tx, *c.LojaID); err != nil {
				return err
			}
		}
		if in.SoQuemNaoAbriu && c.IniciadaEm == nil {
			return apperr.Conflict("A promoção ainda não tem destinatários enviados.")
		}
		p := authctx.Atual(ctx)
		var autor, origem *uuid.UUID
		if p.UserID != uuid.Nil {
			autor = &p.UserID
		}
		if in.SoQuemNaoAbriu {
			origem = &id
		}
		nome := []rune(c.Nome)
		if len(nome) > 92 {
			nome = nome[:92]
		}
		out, err = lerCampanha(tx.QueryRow(ctx, `INSERT INTO mk_campanhas
			(nome,assunto,pre_cabecalho,remetente_nome,responder_para,loja_id,condicoes,combinar,blocos,criado_por,nao_abriu_de)
			VALUES ($2, $3,$4,$5,$6,$7,$8,$9,$10,$11,$1) RETURNING `+colunasCampanha,
			origem, "Cópia: "+string(nome), c.Assunto, c.PreCabecalho, c.RemetenteNome, c.ResponderPara, c.LojaID, c.Condicoes, c.Combinar, c.Blocos, autor))
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "mk_campanha", out.ID, "duplicada", map[string]any{"origem_id": id})
	})
	return
}

type EnviarTesteCampanhaMarketing struct {
	Emails []string `json:"emails" minItems:"1" maxItems:"5"`
}

func (s *Service) EnviarTesteCampanha(ctx context.Context, id uuid.UUID, in EnviarTesteCampanhaMarketing) error {
	if err := perms.Require(ctx, enviarPromocao); err != nil {
		return err
	}
	if s.sender == nil || !s.sender.Ativo() {
		return apperr.Conflict("O envio de promoções da plataforma está indisponível.")
	}
	c, err := s.Campanha(ctx, id)
	if err != nil {
		return err
	}
	if err := conferirConteudo(c); err != nil {
		return err
	}
	if len(in.Emails) < 1 || len(in.Emails) > 5 {
		return apperr.InvalidMsg("Informe de um a cinco endereços de teste.")
	}
	emails := make(map[string]bool, len(in.Emails))
	for _, email := range in.Emails {
		email = texto.NormalizarEmail(email)
		if !texto.EmailValido(email) {
			return apperr.InvalidMsg("Informe endereços de teste válidos.")
		}
		emails[email] = true
	}
	p := authctx.Atual(ctx)
	destinatarios := make([]string, 0, len(emails))
	for email := range emails {
		destinatarios = append(destinatarios, email)
	}
	var msg mail.Msg
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var permitidos int
		if err := tx.QueryRow(ctx, `SELECT count(DISTINCT lower(btrim(email))) FROM users
			WHERE ativo AND lower(btrim(email))=ANY($1)`, destinatarios).Scan(&permitidos); err != nil {
			return err
		}
		if permitidos != len(destinatarios) {
			return apperr.InvalidMsg("Use apenas e-mails de usuários ativos da empresa.")
		}
		var err error
		msg, err = s.renderCampanha(ctx, tx, c, "Cliente", nil, "", "", "")
		return err
	}); err != nil {
		return err
	}
	suprimidos, err := s.supressao.SupressoesMarketing(ctx, destinatarios)
	if err != nil {
		return err
	}
	for _, email := range destinatarios {
		if suprimidos[email] {
			return apperr.Conflict("Um dos endereços está bloqueado pela plataforma.")
		}
	}
	msg.Assunto = "[TESTE] " + msg.Assunto
	err = s.db.SysTx(ctx, func(trava pgx.Tx) error {
		if _, err := trava.Exec(ctx, `SET LOCAL lock_timeout = '20s'`); err != nil {
			return err
		}
		if _, err := trava.Exec(ctx, `SELECT pg_advisory_xact_lock(673151)`); err != nil {
			if db.Violou(err, db.PGLockIndisponivel) {
				return apperr.Conflict("O envio anterior ainda está em andamento. Tente novamente em instantes.")
			}
			return err
		}
		agora := time.Now()
		pausada, err := contaPausada(ctx, trava, agora)
		if err != nil {
			return err
		}
		if pausada {
			return apperr.Conflict("O envio de promoções da plataforma está temporariamente suspenso.")
		}
		// Confirma a reserva do lote antes do primeiro contato com o provedor.
		tag, err := s.db.Sys.Exec(ctx, `INSERT INTO mk_cota_diaria(dia,enviados_promocao,testes_por_empresa)
			VALUES ($1::text::date,$3::integer,jsonb_build_object($2::text,$3::integer))
			ON CONFLICT (dia) DO UPDATE SET enviados_promocao=mk_cota_diaria.enviados_promocao+$3,
				testes_por_empresa=jsonb_set(mk_cota_diaria.testes_por_empresa,ARRAY[$2::text],
					to_jsonb(coalesce((mk_cota_diaria.testes_por_empresa->>$2)::integer,0)+$3))
			WHERE mk_cota_diaria.enviados_promocao+$3 <= 300-greatest(30,mk_cota_diaria.enviados_sistema)
				AND coalesce((mk_cota_diaria.testes_por_empresa->>$2)::integer,0)+$3 <= 10`,
			diaCota(agora), p.TenantID.String(), len(destinatarios))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.Conflict("A cota diária de promoções ou de dez envios de teste por empresa foi atingida.")
		}
		for _, email := range destinatarios {
			msg.Para = email
			if _, falha := s.sender.EnviarPromocao(ctx, mail.Promocao{Msg: msg, ID: uuid.New(), CampanhaID: c.ID, RemetenteNome: c.RemetenteNome}); falha != nil {
				if _, err := s.pausarConta(ctx, agora, falha); err != nil {
					return err
				}
				return apperr.Conflict("O provedor não confirmou o envio de teste.")
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	// o teste já saiu: a falha do registro não desfaz nem repete o envio (TxRegistrando avisa a falha)
	_ = s.db.TxRegistrando(ctx, "marketing: registrar envio de teste", func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "mk_campanha", id, "teste_enviado", map[string]any{"quantidade": len(destinatarios)})
	})
	return nil
}
