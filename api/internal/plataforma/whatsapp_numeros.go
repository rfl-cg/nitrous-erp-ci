package plataforma

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/mensageria"
)

// CD-36: os números de WhatsApp das empresas, o provedor e os limites, e a pausa dos envios. Só contagens e estado:
// nenhum telefone, nome de instância, contato ou texto sai daqui. Conectar o número do Nitrous é do iam
// (/plataforma/whatsapp), com senha e código do autenticador.

// NumeroEmpresaWhatsApp é o número de uma empresa com o canal ativado.
type NumeroEmpresaWhatsApp struct {
	Empresa      string     `json:"empresa"`
	Situacao     string     `json:"situacao" enum:"conectado,desconectado,sem_informacao"`
	Desde        *time.Time `json:"desde,omitempty" doc:"Desde quando está nesta situação; ausente sem informação"`
	EnviadasHoje int        `json:"enviadas_hoje" doc:"Mensagens que saíram hoje (Brasília)"`
	FalhasHoje   int        `json:"falhas_hoje" doc:"Mensagens que a fila desistiu de enviar hoje"`
}

// EnvioWhatsAppDia é o resultado dos envios das empresas em um dia de Brasília.
type EnvioWhatsAppDia struct {
	Dia            string `json:"dia" doc:"AAAA-MM-DD (Brasília)"`
	Entregues      int    `json:"entregues" doc:"Com confirmação de entrega ou de leitura"`
	SemConfirmacao int    `json:"sem_confirmacao" doc:"Enviadas, sem confirmação de entrega até agora"`
	Falhas         int    `json:"falhas"`
}

// PausaWhatsApp é a pausa dos envios de WhatsApp das empresas.
type PausaWhatsApp struct {
	Pausado bool       `json:"pausado"`
	Versao  int        `json:"versao" doc:"Envie de volta ao mudar; se outra pessoa mudou antes, a resposta é 409"`
	Desde   *time.Time `json:"desde,omitempty" doc:"Última mudança"`
}

// LimitesWhatsApp são os limites que valem para um canal novo e o teto de números da plataforma (só leitura).
type LimitesWhatsApp struct {
	PorMinuto     int `json:"por_minuto"`
	PorDia        int `json:"por_dia"`
	PorContatoDia int `json:"por_contato_dia"`
	TetoNumeros   int `json:"teto_numeros" doc:"Números de empresas que a plataforma aceita"`
}

// WhatsAppNumeros alimenta a parte das empresas da tela «WhatsApp».
type WhatsAppNumeros struct {
	Empresas     []NumeroEmpresaWhatsApp `json:"empresas" doc:"Empresas com o canal ativado: desconectadas primeiro"`
	EnviadasHoje int                     `json:"enviadas_hoje" doc:"De todas as empresas"`
	FalhasHoje   int                     `json:"falhas_hoje"`
	NaFila       int                     `json:"na_fila" doc:"Aguardando envio ou em envio agora"`
	Dias         []EnvioWhatsAppDia      `json:"dias" doc:"14 dias, do mais antigo ao de hoje"`
	EnvioReal    bool                    `json:"envio_real" doc:"Este servidor envia de verdade as mensagens das empresas"`
	Limites      LimitesWhatsApp         `json:"limites"`
	Pausa        PausaWhatsApp           `json:"pausa"`
}

// EntradaPausaWhatsApp liga ou desliga a pausa.
type EntradaPausaWhatsApp struct {
	Pausado bool   `json:"pausado"`
	Versao  int    `json:"versao"`
	Motivo  string `json:"motivo" minLength:"10" maxLength:"300"`
}

// pausaGravada é o JSON em plataforma_config.
type pausaGravada struct {
	Pausado bool      `json:"pausado"`
	Versao  int       `json:"versao"`
	Em      time.Time `json:"em"`
}

func (p pausaGravada) saida() PausaWhatsApp {
	out := PausaWhatsApp{Pausado: p.Pausado, Versao: p.Versao}
	if !p.Em.IsZero() {
		out.Desde = &p.Em
	}
	return out
}

func lerPausaWhatsApp(ctx context.Context, tx pgx.Tx, travar bool) (p pausaGravada, err error) {
	sql := `SELECT valor FROM plataforma_config WHERE chave = $1`
	if travar {
		sql += ` FOR UPDATE` // x:ok sql: sufixo literal
	}
	var valor string
	if err := tx.QueryRow(ctx, sql, mensageria.ChavePausaWhatsApp).Scan(&valor); err != nil {
		if err == pgx.ErrNoRows {
			return p, nil
		}
		return p, err
	}
	return p, json.Unmarshal([]byte(valor), &p)
}

// WhatsAppNumeros reúne os números das empresas, os envios e a pausa.
func (s *Service) WhatsAppNumeros(ctx context.Context) (WhatsAppNumeros, error) {
	if _, err := s.Dono(ctx); err != nil {
		return WhatsAppNumeros{}, err
	}
	out := WhatsAppNumeros{Empresas: []NumeroEmpresaWhatsApp{}, Dias: []EnvioWhatsAppDia{}, EnvioReal: s.envioRealWA,
		Limites: LimitesWhatsApp{PorMinuto: mensageria.LimitePorMinutoPadrao, PorDia: mensageria.LimitePorDiaPadrao,
			PorContatoDia: mensageria.LimitePorContatoDiaPadrao, TetoNumeros: s.tetoNumerosWA}}
	if out.Limites.TetoNumeros <= 0 {
		out.Limites.TetoNumeros = mensageria.MaxInstanciasPadrao
	}
	agora := s.Now().In(br.Local())
	hoje := time.Date(agora.Year(), agora.Month(), agora.Day(), 0, 0, 0, 0, br.Local())
	primeiro := hoje.AddDate(0, 0, 1-diasConsumo)
	porDia := map[string]EnvioWhatsAppDia{}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT e.nome, n.ativo, n.situacao, n.desde, n.enviadas, n.falhas, n.fila
			FROM app_console_whatsapp_numeros($1) n JOIN app_console_tenants() e ON e.id = n.tenant_id`, hoje)
		if err != nil {
			return err
		}
		var ativo bool
		var fila int
		var n NumeroEmpresaWhatsApp
		if _, err := pgx.ForEachRow(rows, []any{&n.Empresa, &ativo, &n.Situacao, &n.Desde, &n.EnviadasHoje, &n.FalhasHoje, &fila}, func() error {
			// os totais contam todos os canais, também o desativado hoje; a lista, só os ativados
			out.EnviadasHoje += n.EnviadasHoje
			out.FalhasHoje += n.FalhasHoje
			out.NaFila += fila
			if ativo {
				out.Empresas = append(out.Empresas, n)
			}
			return nil
		}); err != nil {
			return err
		}
		dias, err := tx.Query(ctx, `SELECT dia::text, entregues, sem_confirmacao, falhas FROM app_console_whatsapp_envios($1)`, primeiro)
		if err != nil {
			return err
		}
		var d EnvioWhatsAppDia
		if _, err := pgx.ForEachRow(dias, []any{&d.Dia, &d.Entregues, &d.SemConfirmacao, &d.Falhas}, func() error {
			porDia[d.Dia] = d
			return nil
		}); err != nil {
			return err
		}
		p, err := lerPausaWhatsApp(ctx, tx, false)
		out.Pausa = p.saida()
		return err
	})
	if err != nil {
		return WhatsAppNumeros{}, err
	}
	for i := range diasConsumo {
		k := primeiro.AddDate(0, 0, i).Format("2006-01-02")
		d := porDia[k]
		d.Dia = k
		out.Dias = append(out.Dias, d)
	}
	ordem := map[string]int{"desconectado": 0, "sem_informacao": 1, "conectado": 2}
	slices.SortStableFunc(out.Empresas, func(a, b NumeroEmpresaWhatsApp) int {
		if c := ordem[a.Situacao] - ordem[b.Situacao]; c != 0 {
			return c
		}
		return strings.Compare(strings.ToLower(a.Empresa), strings.ToLower(b.Empresa))
	})
	return out, nil
}

// PausarWhatsApp liga ou desliga a pausa dos envios de WhatsApp das empresas. Pedir o que já vale não muda nada nem
// gera auditoria.
func (s *Service) PausarWhatsApp(ctx context.Context, in EntradaPausaWhatsApp) (PausaWhatsApp, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return PausaWhatsApp{}, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return PausaWhatsApp{}, err
	}
	var out PausaWhatsApp
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		// a linha nasce antes da trava, para duas mudanças ao mesmo tempo entrarem em fila
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ($1, '{}') ON CONFLICT (chave) DO NOTHING`, mensageria.ChavePausaWhatsApp); err != nil {
			return err
		}
		atual, err := lerPausaWhatsApp(ctx, tx, true)
		if err != nil {
			return err
		}
		if atual.Pausado == in.Pausado {
			out = atual.saida()
			return nil
		}
		if atual.Versao != in.Versao {
			return apperr.Conflict("A pausa foi alterada em outra sessão. Atualize a tela e tente novamente.")
		}
		nova := pausaGravada{Pausado: in.Pausado, Versao: atual.Versao + 1, Em: s.Now().UTC()}
		valor, err := json.Marshal(nova)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE plataforma_config SET valor = $2, atualizado_em = now() WHERE chave = $1`, mensageria.ChavePausaWhatsApp, string(valor)); err != nil {
			return err
		}
		out = nova.saida()
		acao := "whatsapp.envios.retomar"
		if in.Pausado {
			acao = "whatsapp.envios.pausar"
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: acao, AlvoTipo: "config", AlvoNome: "envios por WhatsApp", Motivo: motivo})
	})
	return out, err
}
