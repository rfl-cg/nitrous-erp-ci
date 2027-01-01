package plataforma

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/retencao"
	"nitrous/api/internal/platform/whatsapp"
)

// WA-03: operação do WhatsApp da plataforma. (1) O webhook CONNECTION_UPDATE da Evolution grava o estado de cada instância e, quando o número
// da PLATAFORMA cai, avisa os donos pelo sino do console e por e-mail (uma vez por queda; «voltou» quando reconecta). (2) O painel de consumo
// lê só agregados. (3) Um expurgo diário apaga códigos de verificação e registros de envio antigos.

const maxInstanciasWA = 500

var reInstancia = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// ComProvedorWhatsApp liga a consulta do estado ao vivo no painel (opcional; sem ela o painel mostra só o que o webhook registrou).
func (s *Service) ComProvedorWhatsApp(p whatsapp.Provedor) *Service { s.provWA = p; return s }

type aviso struct {
	nivel, titulo, detalhe string
	email                  bool
}

// RegistrarConexao grava um evento de conexão (estado: open, connecting ou close) de uma instância da Evolution. Eventos repetidos não fazem nada;
// só mudanças de estado entram no histórico. Para a instância da plataforma:
//   - o número que JÁ esteve conectado e vai para «close» abre uma queda: o sino recebe um aviso e, se não houve outro e-mail de queda nos últimos
//     10 minutos (oscilação), os donos recebem um e-mail (e o sino também só avisa nessa condição). Enquanto a queda segue aberta (close, connecting, close...) não há aviso novo;
//   - o estado «open» fecha a queda: o sino recebe «voltou» e, se o e-mail da queda saiu, os donos recebem o «voltou».
//
// O estado e o sino são gravados na mesma transação (linha trancada), então webhooks repetidos ou simultâneos avisam uma vez só. O e-mail sai
// depois do commit, e uma falha dele só vai para o log.
func (s *Service) RegistrarConexao(ctx context.Context, instancia, estado string) {
	if !reInstancia.MatchString(instancia) || (estado != "open" && estado != "connecting" && estado != "close") {
		return
	}
	da := instancia == s.instanciaWA
	agora := s.Now()
	var avisos []aviso
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		avisos = nil
		// teto de instâncias distintas: nomes novos além dele são ignorados (o webhook é autenticado, mas a tabela não cresce sem limite)
		var existe bool
		var total int
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plataforma_whatsapp_estado WHERE instancia = $1), (SELECT count(*)::int FROM plataforma_whatsapp_estado)`, instancia).Scan(&existe, &total); err != nil {
			return err
		}
		if !existe && !da && total >= maxInstanciasWA {
			slog.WarnContext(ctx, "console: instâncias de WhatsApp acima do teto; evento ignorado", "teto", maxInstanciasWA)
			return nil
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_whatsapp_estado (instancia, da_plataforma) VALUES ($1, $2) ON CONFLICT (instancia) DO NOTHING`, instancia, da); err != nil {
			return err
		}
		var antes string
		var conectou, emQueda, notificada bool
		var ultimo *time.Time
		var quedaEm *time.Time
		if err := tx.QueryRow(ctx, `SELECT estado, conectou_antes, em_queda, queda_notificada, ultimo_aviso_queda_em, queda_em
			FROM plataforma_whatsapp_estado WHERE instancia = $1 FOR UPDATE`, instancia).Scan(&antes, &conectou, &emQueda, &notificada, &ultimo, &quedaEm); err != nil {
			return err
		}
		if antes == estado {
			_, err := tx.Exec(ctx, `UPDATE plataforma_whatsapp_estado SET atualizado_em = $2, da_plataforma = $3 WHERE instancia = $1`, instancia, agora, da)
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_whatsapp_transicoes (id, instancia, de, para, em) VALUES ($1, $2, $3, $4, $5)`,
			uuid.Must(uuid.NewV7()), instancia, antes, estado, agora); err != nil {
			return err
		}
		switch {
		case estado == "open":
			if emQueda && da {
				fora := ""
				if quedaEm != nil {
					fora = " Ficou indisponível por " + duracaoCurta(agora.Sub(*quedaEm)) + "."
				}
				if notificada { // sem aviso da queda (oscilação), sem «voltou»
					avisos = append(avisos, aviso{"info", "WhatsApp da plataforma reconectado", "O número reconectou às " + hora(agora) + "." + fora + " Os códigos voltam a ser enviados pelo WhatsApp e o Assistente responde novamente.", true})
				}
			}
			emQueda, quedaEm, notificada = false, nil, false
			conectou = true
		case estado == "close" && conectou && !emQueda:
			emQueda, quedaEm = true, &agora
			if da {
				if ultimo == nil || agora.Sub(*ultimo) >= s.flapJanela {
					ultimo, notificada = &agora, true
					avisos = append(avisos, aviso{"critico", "WhatsApp da plataforma desconectado", "A Evolution informou que o número desconectou às " + hora(agora) + ". Enquanto isso, os códigos de verificação são enviados apenas por e-mail e o Assistente do WhatsApp não responde. Reconecte pelo QR code em Minha conta › Celular e códigos › WhatsApp da plataforma.", true})
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE plataforma_whatsapp_estado SET estado = $2, desde = $3, atualizado_em = $3, da_plataforma = $4,
			conectou_antes = $5, em_queda = $6, queda_em = $7, queda_notificada = $8, ultimo_aviso_queda_em = $9 WHERE instancia = $1`,
			instancia, estado, agora, da, conectou, emQueda, quedaEm, notificada, ultimo); err != nil {
			return err
		}
		for _, a := range avisos {
			if _, err := tx.Exec(ctx, `INSERT INTO plataforma_sino (id, criado_em, nivel, area, titulo, detalhe) VALUES ($1, $2, $3, 'whatsapp', $4, $5)`,
				uuid.Must(uuid.NewV7()), agora, a.nivel, a.titulo, a.detalhe); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		slog.ErrorContext(ctx, "console: estado da conexão do WhatsApp", "err", err)
		return
	}
	for _, a := range avisos {
		if a.email {
			s.avisarDonos(context.WithoutCancel(ctx), a)
		}
	}
}

func hora(t time.Time) string {
	t = t.In(br.Local())
	return t.Format("15:04")
}

func duracaoCurta(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "menos de 1 minuto"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d/time.Minute))
	default:
		return fmt.Sprintf("%d h %02d min", int(d/time.Hour), int(d%time.Hour/time.Minute))
	}
}

// avisarDonos manda o aviso por e-mail a cada dono da plataforma (NITROUS_ADMIN_PRODUTO_EMAILS); sem SMTP, só o sino.
func (s *Service) avisarDonos(ctx context.Context, a aviso) {
	s.enviarAviso(ctx, s.donos, "console: aviso do WhatsApp", a.titulo, a.detalhe+"\n\nNitrous · console do dono\n")
}

// ---------- Sino do console ----------

type ItemSinoConsole struct {
	ID      uuid.UUID  `json:"id"`
	Quando  time.Time  `json:"quando"`
	Nivel   string     `json:"nivel" enum:"critico,atencao,info"`
	Area    string     `json:"area"`
	Titulo  string     `json:"titulo"`
	Detalhe string     `json:"detalhe"`
	LidoEm  *time.Time `json:"lido_em,omitempty"`
}

type SinoConsole struct {
	NaoLidos int               `json:"nao_lidos"`
	Itens    []ItemSinoConsole `json:"itens" doc:"Os 30 mais recentes"`
}

func (s *Service) Sino(ctx context.Context) (SinoConsole, error) {
	if _, err := s.Dono(ctx); err != nil {
		return SinoConsole{}, err
	}
	out := SinoConsole{Itens: []ItemSinoConsole{}}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM plataforma_sino WHERE lido_em IS NULL`).Scan(&out.NaoLidos); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, criado_em, nivel, area, titulo, detalhe, lido_em FROM plataforma_sino ORDER BY criado_em DESC, id DESC LIMIT 30`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a ItemSinoConsole
			if err := rows.Scan(&a.ID, &a.Quando, &a.Nivel, &a.Area, &a.Titulo, &a.Detalhe, &a.LidoEm); err != nil {
				return err
			}
			out.Itens = append(out.Itens, a)
		}
		return rows.Err()
	})
	return out, err
}

// MarcarSinoLido marca todos os avisos como lidos e devolve a lista atualizada.
func (s *Service) MarcarSinoLido(ctx context.Context) (SinoConsole, error) {
	if _, err := s.Dono(ctx); err != nil {
		return SinoConsole{}, err
	}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE plataforma_sino SET lido_em = now() WHERE lido_em IS NULL`)
		return err
	})
	if err != nil {
		return SinoConsole{}, err
	}
	return s.Sino(ctx)
}

// ---------- Painel de consumo ----------

type EstadoNumeroWhatsApp struct {
	Instancia    string     `json:"instancia"`
	DaPlataforma bool       `json:"da_plataforma"`
	Estado       string     `json:"estado" enum:"desconhecido,open,connecting,close" doc:"Último estado informado pela Evolution (webhook)"`
	Situacao     string     `json:"situacao" enum:"conectado,conectando,desconectado,desconhecido"`
	Desde        *time.Time `json:"desde,omitempty"`
	EmQueda      bool       `json:"em_queda"`
	QuedaEm      *time.Time `json:"queda_em,omitempty"`
}

type TransicaoNumeroWhatsApp struct {
	Nome      string    `json:"nome" doc:"Número do Nitrous ou o nome da empresa"`
	Instancia string    `json:"instancia"`
	De        string    `json:"de"`
	Para      string    `json:"para"`
	Em        time.Time `json:"em"`
}

type ConsumoWhatsAppDia struct {
	Dia            string `json:"dia" doc:"AAAA-MM-DD (Brasília)"`
	CodigosWhats   int    `json:"codigos_whatsapp" doc:"Códigos enviados pelo WhatsApp"`
	CodigosEmail   int    `json:"codigos_email" doc:"Códigos enviados por e-mail (canal escolhido ou reserva)"`
	Recuperacao    int    `json:"recuperacao" doc:"Códigos de recuperar a senha"`
	SegundoFator   int    `json:"segundo_fator" doc:"Códigos de segundo fator (entrada)"`
	Confirmacao    int    `json:"confirmacao" doc:"Códigos de confirmar o celular"`
	Falhas         int    `json:"falhas" doc:"Envios que falharam (o código seguiu por e-mail quando era WhatsApp)"`
	Recebidas      int    `json:"recebidas" doc:"Mensagens recebidas pelo Assistente do WhatsApp"`
	Respondidas    int    `json:"respondidas" doc:"Mensagens que o Assistente respondeu (sem contar as que deram erro)"`
	ErrosAssistent int    `json:"erros_assistente"`
}

type WhatsAppOperacao struct {
	Configurado  bool                      `json:"configurado" doc:"Há provedor de WhatsApp ativado nesta API"`
	AoVivo       *bool                     `json:"ao_vivo,omitempty" doc:"Estado consultado agora na Evolution (nulo = sem resposta ou sem provedor)"`
	Plataforma   EstadoNumeroWhatsApp      `json:"plataforma"`
	Hoje         ConsumoWhatsAppDia        `json:"hoje"`
	Total        ConsumoWhatsAppDia        `json:"total_periodo"`
	Dias         []ConsumoWhatsAppDia      `json:"dias" doc:"14 dias, do mais antigo ao de hoje"`
	Transicoes   []TransicaoNumeroWhatsApp `json:"transicoes" doc:"As 15 mudanças de estado mais recentes"`
	RetencaoDias int                       `json:"retencao_dias" doc:"Dias que os códigos e os registros de envio ficam armazenados (0 = expurgo desativado)"`
}

func situacaoDe(estado string) string {
	switch estado {
	case "open":
		return "conectado"
	case "connecting":
		return "conectando"
	case "close":
		return "desconectado"
	}
	return "desconhecido"
}

const diasConsumo = 14

func (s *Service) WhatsAppOperacao(ctx context.Context) (WhatsAppOperacao, error) {
	if _, err := s.Dono(ctx); err != nil {
		return WhatsAppOperacao{}, err
	}
	out := WhatsAppOperacao{Dias: []ConsumoWhatsAppDia{}, Transicoes: []TransicaoNumeroWhatsApp{}, RetencaoDias: s.retencaoCodDia,
		Configurado: s.provWA != nil, Plataforma: EstadoNumeroWhatsApp{Instancia: s.instanciaWA, DaPlataforma: true, Estado: "desconhecido", Situacao: "desconhecido"}}
	ref := s.Now()
	ref = ref.In(br.Local())
	porDia := map[string]*ConsumoWhatsAppDia{}
	for i := diasConsumo - 1; i >= 0; i-- {
		k := ref.AddDate(0, 0, -i).Format("2006-01-02")
		d := &ConsumoWhatsAppDia{Dia: k}
		porDia[k] = d
	}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT instancia, da_plataforma, estado, desde, em_queda, queda_em FROM plataforma_whatsapp_estado ORDER BY da_plataforma DESC, instancia LIMIT 201`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var c EstadoNumeroWhatsApp
			var desde time.Time
			if err := rows.Scan(&c.Instancia, &c.DaPlataforma, &c.Estado, &desde, &c.EmQueda, &c.QuedaEm); err != nil {
				rows.Close()
				return err
			}
			c.Desde, c.Situacao = &desde, situacaoDe(c.Estado)
			if c.DaPlataforma {
				out.Plataforma = c
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		// o nome da instância de uma empresa não sai: a tela mostra a empresa
		tr, err := tx.Query(ctx, `SELECT CASE WHEN t.instancia = $1 THEN t.instancia ELSE '' END,
				CASE WHEN t.instancia = $1 THEN 'Número do Nitrous' ELSE coalesce(e.nome, 'Empresa não identificada') END, t.de, t.para, t.em
			FROM plataforma_whatsapp_transicoes t
			LEFT JOIN msg_canais c ON c.instancia = t.instancia
			LEFT JOIN app_console_tenants() e ON e.id = c.tenant_id
			ORDER BY t.em DESC, t.id DESC LIMIT 15`, s.instanciaWA)
		if err != nil {
			return err
		}
		for tr.Next() {
			var t TransicaoNumeroWhatsApp
			if err := tr.Scan(&t.Instancia, &t.Nome, &t.De, &t.Para, &t.Em); err != nil {
				tr.Close()
				return err
			}
			out.Transicoes = append(out.Transicoes, t)
		}
		tr.Close()
		if err := tr.Err(); err != nil {
			return err
		}
		cod, err := tx.Query(ctx, `SELECT dia::text, finalidade, canal, status, total FROM app_console_codigos_consumo($1)`, diasConsumo)
		if err != nil {
			return err
		}
		for cod.Next() {
			var dia, fin, canal, status string
			var n int
			if err := cod.Scan(&dia, &fin, &canal, &status, &n); err != nil {
				cod.Close()
				return err
			}
			d := porDia[dia]
			if d == nil {
				continue
			}
			if status == "falhou" {
				d.Falhas += n
				continue
			}
			if status != "enviado" {
				continue
			}
			if canal == "whatsapp" {
				d.CodigosWhats += n
			} else {
				d.CodigosEmail += n
			}
			switch fin {
			case "recuperar":
				d.Recuperacao += n
			case "entrada":
				d.SegundoFator += n
			case "confirmar":
				d.Confirmacao += n
			}
		}
		cod.Close()
		if err := cod.Err(); err != nil {
			return err
		}
		tu, err := tx.Query(ctx, `SELECT dia::text, tipo, total FROM app_console_whatsapp_turnos($1)`, diasConsumo)
		if err != nil {
			return err
		}
		defer tu.Close()
		for tu.Next() {
			var dia, tipo string
			var n int
			if err := tu.Scan(&dia, &tipo, &n); err != nil {
				return err
			}
			d := porDia[dia]
			if d == nil {
				continue
			}
			d.Recebidas += n
			if tipo == "erro" {
				d.ErrosAssistent += n
			} else {
				d.Respondidas += n
			}
		}
		return tu.Err()
	})
	if err != nil {
		return out, err
	}
	for i := diasConsumo - 1; i >= 0; i-- {
		d := *porDia[ref.AddDate(0, 0, -i).Format("2006-01-02")]
		out.Dias = append(out.Dias, d)
		t := &out.Total
		t.CodigosWhats += d.CodigosWhats
		t.CodigosEmail += d.CodigosEmail
		t.Recuperacao += d.Recuperacao
		t.SegundoFator += d.SegundoFator
		t.Confirmacao += d.Confirmacao
		t.Falhas += d.Falhas
		t.Recebidas += d.Recebidas
		t.Respondidas += d.Respondidas
		t.ErrosAssistent += d.ErrosAssistent
	}
	out.Hoje = out.Dias[len(out.Dias)-1]
	out.Total.Dia = ""
	if s.provWA != nil {
		c, cancela := context.WithTimeout(ctx, 4*time.Second)
		defer cancela()
		if st, err := s.provWA.Estado(c); err == nil {
			out.AoVivo = &st.Conectado
		}
	}
	return out, nil
}

// ---------- Expurgo dos códigos antigos ----------

// PurgarCodigos apaga os códigos de verificação e os registros de envio com mais de `dias` dias (mínimo 2: o limite de envios por destino e por
// empresa só olha as últimas 24 horas), o histórico de mudanças de estado com mais de 90 dias, os avisos do sino lidos há mais de 90 dias e os alertas encerrados há mais de 90 dias.
// Devolve quantos códigos e quantos registros de envio saíram.
func (s *Service) PurgarCodigos(ctx context.Context, dias int) (codigos, envios int64, err error) {
	if dias < 2 {
		return 0, 0, apperr.InvalidMsg("O expurgo mantém pelo menos 2 dias.")
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		t, err := tx.Exec(ctx, `DELETE FROM codigos_verificacao WHERE criado_em < now() - make_interval(days => $1)`, dias)
		if err != nil {
			return err
		}
		codigos = t.RowsAffected()
		if t, err = tx.Exec(ctx, `DELETE FROM codigos_envios WHERE criado_em < now() - make_interval(days => $1)`, dias); err != nil {
			return err
		}
		envios = t.RowsAffected()
		if _, err := tx.Exec(ctx, `DELETE FROM plataforma_whatsapp_transicoes WHERE em < now() - interval '90 days'`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM plataforma_sino WHERE lido_em IS NOT NULL AND lido_em < now() - interval '90 days'`); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM plataforma_deteccoes WHERE resolvido_em < now() - interval '90 days' AND entregue_em IS NOT NULL`)
		return err
	})
	return codigos, envios, err
}

const intervaloExpurgoCodigos = 24 * time.Hour

// RotinaRetencao é a rotina diária dos códigos antigos no registro único (platform/retencao), a primeira rodada 3 minutos depois da
// subida. Sem NITROUS_WHATSAPP_CODIGOS_RETENCAO_DIAS (0) o intervalo é zero e o registro a deixa desligada.
func (s *Service) RotinaRetencao() retencao.Rotina {
	intervalo := intervaloExpurgoCodigos
	if s.retencaoCodDia <= 0 {
		intervalo = 0
	}
	return retencao.Rotina{
		Nome: "whatsapp-codigos", Tabelas: []string{"codigos_verificacao", "codigos_envios", "plataforma_whatsapp_transicoes", "plataforma_sino"},
		Intervalo: intervalo, Atraso: 3 * time.Minute,
		Regra: "códigos de verificação e registros de envio com mais de NITROUS_WHATSAPP_CODIGOS_RETENCAO_DIAS dias (mínimo 2); transições do número e avisos lidos do sino do console com mais de 90 dias",
		Executar: func(ctx context.Context) (int64, error) {
			c, e, err := s.PurgarCodigos(ctx, max(s.retencaoCodDia, 2))
			return c + e, err
		},
	}
}
