package pacote

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// ConfigPacote é o envio automático do pacote: todo mês, no dia escolhido, às 8h (Brasília), com as notas do mês anterior.
type ConfigPacote struct {
	Ativo           bool          `json:"ativo"`
	Dia             int           `json:"dia" minimum:"1" maximum:"28" doc:"Dia do mês do envio (1 a 28), às 8h"`
	Email           string        `json:"email" doc:"E-mail do contador"`
	CopiaPara       string        `json:"copia_para" doc:"E-mail que recebe uma cópia (vazio: sem cópia)"`
	LojaIDs         []uuid.UUID   `json:"loja_ids" doc:"Vazio: todas as lojas da empresa"`
	Conteudo        Conteudo      `json:"conteudo"`
	ProximoEnvio    *ProximoEnvio `json:"proximo_envio" doc:"Apenas quando o envio está ativado"`
	EmailDisponivel bool          `json:"email_disponivel"`
}

// ProximoEnvio é a próxima saída do pacote automático.
type ProximoEnvio struct {
	Data    string `json:"data" doc:"AAAA-MM-DD"`
	Mes     string `json:"mes" doc:"AAAA-MM do pacote a enviar"`
	MesNome string `json:"mes_nome"`
}

// EntradaConfig é o corpo de PUT /fiscal/pacote-contador/config.
type EntradaConfig struct {
	Ativo     bool        `json:"ativo"`
	Dia       int         `json:"dia" minimum:"1" maximum:"28"`
	Email     string      `json:"email" maxLength:"254" doc:"Obrigatório com o envio ativado"`
	CopiaPara string      `json:"copia_para,omitempty" required:"false" maxLength:"254"`
	LojaIDs   []uuid.UUID `json:"loja_ids,omitempty" maxItems:"200" required:"false" doc:"Vazio: todas as lojas"`
	Conteudo  *Conteudo   `json:"conteudo,omitempty" required:"false" doc:"Vazio: tudo"`
}

type linhaConfig struct {
	ConfigPacote
	ultimoMes *time.Time
	gravada   bool
}

func horarioEnvio(mesEnvio time.Time, dia int) time.Time {
	return time.Date(mesEnvio.Year(), mesEnvio.Month(), dia, 8, 0, 0, 0, brt)
}

// diaDaColuna lê uma coluna «date» (meia-noite UTC) como o mesmo dia civil em Brasília.
func diaDaColuna(t time.Time) time.Time { return br.InicioMesEm(t, brt) }

// proximoEnvio devolve quando sai o próximo pacote e de que mês ele é.
func proximoEnvio(dia int, ultimo *time.Time, agora time.Time) ProximoEnvio {
	m := br.InicioMes(agora.In(brt))
	for i := 0; i < 3; i++ {
		pacote := m.AddDate(0, -1, 0)
		feito := ultimo != nil && !diaDaColuna(*ultimo).Before(pacote)
		if h := horarioEnvio(m, dia); !feito && !agora.After(h) {
			return ProximoEnvio{Data: h.Format("2006-01-02"), Mes: pacote.Format("2006-01"), MesNome: nomeMes(pacote)}
		}
		m = m.AddDate(0, 1, 0)
	}
	pacote := m.AddDate(0, -1, 0)
	return ProximoEnvio{Data: horarioEnvio(m, dia).Format("2006-01-02"), Mes: pacote.Format("2006-01"), MesNome: nomeMes(pacote)}
}

// vencido: já passou da hora do envio deste mês e o pacote do mês anterior ainda não foi tratado.
func vencido(dia int, ultimo *time.Time, agora time.Time) (pacote time.Time, sim bool) {
	m := br.InicioMes(agora.In(brt))
	pacote = m.AddDate(0, -1, 0)
	feito := ultimo != nil && !diaDaColuna(*ultimo).Before(pacote)
	return pacote, !feito && !agora.Before(horarioEnvio(m, dia))
}

func lerConfig(ctx context.Context, tx pgx.Tx, travar bool) (linhaConfig, error) {
	c := linhaConfig{ConfigPacote: ConfigPacote{Dia: 5, LojaIDs: []uuid.UUID{}, Conteudo: Tudo()}}
	var cont []byte
	q := `SELECT ativo, dia, email, copia_para, lojas, conteudo, ultimo_mes FROM pacote_contador_config WHERE tenant_id = app_tenant()`
	if travar {
		q += ` FOR UPDATE`
	}
	var dia int16
	err := tx.QueryRow(ctx, q).Scan(&c.Ativo, &dia, &c.Email, &c.CopiaPara, &c.LojaIDs, &cont, &c.ultimoMes)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	c.Dia, c.gravada = int(dia), true
	c.LojaIDs = uuidsOuNil(c.LojaIDs)
	var guardado Conteudo
	if json.Unmarshal(cont, &guardado) == nil && (guardado.algumDocumento() || guardado.ResumoCSV || guardado.ResumoPDF) {
		c.Conteudo = guardado
	}
	return c, nil
}

// LerConfig devolve a configuração do envio automático (desligado e com o dia 5, enquanto ninguém configurou).
func (s *Service) LerConfig(ctx context.Context) (ConfigPacote, error) {
	if err := perms.Require(ctx, Permissao); err != nil {
		return ConfigPacote{}, err
	}
	var c linhaConfig
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		c, err = lerConfig(ctx, tx, false)
		return err
	})
	if err != nil {
		return ConfigPacote{}, err
	}
	return s.completar(ctx, c), nil
}

func (s *Service) completar(ctx context.Context, c linhaConfig) ConfigPacote {
	out := c.ConfigPacote
	out.EmailDisponivel = s.emailDisponivel(ctx)
	if out.Ativo {
		p := proximoEnvio(out.Dia, c.ultimoMes, s.agora())
		out.ProximoEnvio = &p
	}
	return out
}

// SalvarConfig liga, desliga ou altera o envio automático.
func (s *Service) SalvarConfig(ctx context.Context, in EntradaConfig) (ConfigPacote, error) {
	if err := perms.Require(ctx, Permissao); err != nil {
		return ConfigPacote{}, err
	}
	f := apperr.Fields{}
	if !texto.CabeLista(f, "loja_ids", len(in.LojaIDs), texto.MaxLojas, "A lista de lojas") {
		return ConfigPacote{}, f.Err()
	}
	if in.Dia < 1 || in.Dia > 28 {
		f.Add("dia", "Escolha um dia de 1 a 28.")
	}
	email := strings.TrimSpace(in.Email)
	if in.Email != "" && !texto.EmailValido(email) {
		f.Add("email", msgEmail)
	} else if in.Ativo && in.Email == "" {
		f.Add("email", "Informe o e-mail do contador.")
	}
	copia := in.CopiaPara
	if copia != "" {
		if copia = strings.TrimSpace(copia); !texto.EmailValido(copia) {
			f.Add("copia_para", msgEmail)
		}
	}
	c := conteudoOu(in.Conteudo)
	if err := c.valido(); err != nil {
		return ConfigPacote{}, err
	}
	if in.Ativo && !c.algumDocumento() {
		f.Add("conteudo", "Escolha ao menos um tipo de nota.")
	}
	if err := f.Err(); err != nil {
		return ConfigPacote{}, err
	}
	var out linhaConfig
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		antes, err := lerConfig(ctx, tx, true)
		if err != nil {
			return err
		}
		lojas, todas, err := lojasDoPacote(ctx, tx, in.LojaIDs)
		if err != nil {
			return err
		}
		guardar := []uuid.UUID{} // vazio = todas as lojas da empresa
		if !todas {
			guardar = idsDasLojas(lojas)
		} else if _, irrestrito, err := perms.Lojas(ctx, tx); err != nil {
			return err
		} else if !irrestrito {
			guardar = idsDasLojas(lojas) // quem só acessa algumas lojas não manda as outras ao contador
		}
		if antes.gravada {
			if guardar, err = manterLojasOcultas(ctx, tx, antes.ConfigPacote, guardar, len(in.LojaIDs) == 0, email, copia); err != nil {
				return err
			}
		}
		// Ligar (ou mudar o dia) depois da hora deste mês não manda o mês passado na hora: o primeiro envio é o do mês que vem.
		ultimo := antes.ultimoMes
		if in.Ativo && (!antes.Ativo || antes.Dia != in.Dia) {
			if pacote, sim := vencido(in.Dia, ultimo, s.agora()); sim {
				ultimo = &pacote
			}
		}
		contJSON, _ := json.Marshal(c)
		p := authctx.Atual(ctx)
		var por any
		if p.UserID != uuid.Nil {
			por = p.UserID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO pacote_contador_config (tenant_id, ativo, dia, email, copia_para, lojas, conteudo, ultimo_mes, atualizado_por)
			VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (tenant_id) DO UPDATE SET ativo = $1, dia = $2, email = $3, copia_para = $4, lojas = $5, conteudo = $6, ultimo_mes = $7, atualizado_por = $8, atualizado_em = now()`,
			in.Ativo, in.Dia, email, copia, guardar, contJSON, ultimo, por); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "pacote_contador_config", uuid.Nil, "salvo", map[string]any{"ativo": in.Ativo, "dia": in.Dia}); err != nil {
			return err
		}
		out, err = lerConfig(ctx, tx, false)
		return err
	})
	if err != nil {
		return ConfigPacote{}, err
	}
	return s.completar(ctx, out), nil
}

// manterLojasOcultas não deixa o salvar tirar do envio as lojas que quem salva não vê. Em troca, essa pessoa não muda para
// onde o pacote vai: senão receberia as notas das lojas a que não tem acesso.
func manterLojasOcultas(ctx context.Context, tx pgx.Tx, antes ConfigPacote, guardar []uuid.UUID, pediuTodas bool, email, copia string) ([]uuid.UUID, error) {
	permitidas, irrestrito, err := perms.Lojas(ctx, tx)
	if err != nil || irrestrito {
		return guardar, err
	}
	gravadas := antes.LojaIDs
	if len(gravadas) == 0 {
		rows, err := tx.Query(ctx, `SELECT id FROM lojas`)
		if err != nil {
			return nil, err
		}
		if gravadas, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
			return nil, err
		}
	}
	var ocultas []uuid.UUID
	for _, l := range gravadas {
		if !slices.Contains(permitidas, l) {
			ocultas = append(ocultas, l)
		}
	}
	switch {
	case len(ocultas) == 0:
		return guardar, nil
	case !strings.EqualFold(email, antes.Email) || !strings.EqualFold(copia, antes.CopiaPara): // tirar a cópia também muda o destino
		return nil, apperr.Forbidden("O envio automático inclui lojas a que você não tem acesso: somente quem tem acesso a todas pode alterar os e-mails de destino.")
	case pediuTodas && len(antes.LojaIDs) == 0:
		return []uuid.UUID{}, nil // continua «todas as lojas»
	case pediuTodas && len(ocultas) == len(antes.LojaIDs):
		return antes.LojaIDs, nil // quem não vê nenhuma das gravadas não amplia o envio sem mexer nas lojas
	}
	return append(guardar, ocultas...), nil
}
