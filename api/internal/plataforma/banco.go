package plataforma

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
)

// ---------- Banco e backups (CD-04) ----------

type TabelaGrande struct {
	Tabela string `json:"tabela"`
	Bytes  int64  `json:"bytes"`
	Linhas int64  `json:"linhas_estimadas"`
}

type EmpresaTamanho struct {
	ID     uuid.UUID `json:"id"`
	Nome   string    `json:"nome"`
	Bytes  int64     `json:"bytes"`
	Fracao float64   `json:"fracao" doc:"Parte do total estimado das empresas (0 a 1)"`
}

type ConsultaLenta struct {
	Consulta string  `json:"consulta" doc:"Texto normalizado pelo pg_stat_statements (sem valores)"`
	Chamadas int64   `json:"chamadas"`
	MediaMs  float64 `json:"media_ms"`
	TotalMs  float64 `json:"total_ms"`
}

type Conexoes struct {
	Total  int `json:"total"`
	Maximo int `json:"maximo"`
	Ativas int `json:"ativas"`
}

type ArquivoBackup struct {
	Nome   string    `json:"nome"`
	Bytes  int64     `json:"bytes"`
	Em     time.Time `json:"em"`
	Origem string    `json:"origem" enum:"agendada,deploy,sob_demanda"`
}

const (
	origemAgendada   = "agendada"
	origemDeploy     = "deploy"
	origemSobDemanda = "sob_demanda"
)

// origemDaCopia lê o prefixo que o pgdump-local.sh põe no nome. Sem prefixo é a agenda (é também o que sai antes de um deploy
// enquanto o script novo não estiver instalado).
func origemDaCopia(nome string) string {
	switch {
	case strings.HasPrefix(nome, "nitrous-deploy-"):
		return origemDeploy
	case strings.HasPrefix(nome, "nitrous-manual-"):
		return origemSobDemanda
	}
	return origemAgendada
}

// limiteBackupAgendado: a agenda é diária; 36 h sem cópia agendada é atraso.
const limiteBackupAgendado = 36 * time.Hour

type BackupStatus struct {
	Configurado    bool            `json:"configurado" doc:"Há uma pasta de backups montada para o console"`
	Ultimo         *ArquivoBackup  `json:"ultimo,omitempty" doc:"A cópia mais nova, de qualquer origem"`
	UltimoAgendado *ArquivoBackup  `json:"ultimo_agendado,omitempty"`
	Recentes       []ArquivoBackup `json:"recentes" doc:"Até 14, do mais novo ao mais velho"`
	IdadeHoras     *int            `json:"idade_horas,omitempty" doc:"Idade da última cópia agendada"`
	Atrasado       bool            `json:"atrasado" doc:"Sem cópia agendada há mais de 36 horas"`
	// semAgendadaDesde: a cópia mais antiga quando nenhuma é agendada (zero se há agendada); marca desde quando a agenda é cobrada
	semAgendadaDesde time.Time
	CopiaExterna     CopiaExterna      `json:"copia_externa"`
	TesteRestauracao *TesteRestauracao `json:"teste_restauracao,omitempty"`
}

type CopiaExterna struct {
	Configurada bool       `json:"configurada"`
	UltimoOk    *time.Time `json:"ultimo_ok,omitempty"`
	Detalhe     string     `json:"detalhe"`
	Atrasada    bool       `json:"atrasada" doc:"Configurada e sem cópia confirmada há mais de 26 horas"`
}

type TesteRestauracao struct {
	Em      time.Time `json:"em"`
	Ok      bool      `json:"ok"`
	Duracao int       `json:"duracao_segundos"`
}

// limiteCopiaExterna: a conferência da cópia fora da VPS roda de hora em hora; 26 h sem sucesso é atraso. «configurada» sozinha
// fica verdadeira para sempre.
const limiteCopiaExterna = 26 * time.Hour

// statusBackup é o arquivo status.json que os scripts de backup deixam na pasta de backups (formato em docs/PRODUCAO.md).
type statusBackup struct {
	CopiaExterna *struct {
		Configurada bool       `json:"configurada"`
		UltimoOk    *time.Time `json:"ultimo_ok"`
	} `json:"copia_externa"`
	TesteRestauracao *struct {
		Em      time.Time `json:"em"`
		Ok      bool      `json:"ok"`
		Duracao int       `json:"duracao_segundos"`
	} `json:"teste_restauracao"`
}

func (s *Service) backups() BackupStatus {
	b := BackupStatus{Recentes: []ArquivoBackup{}, CopiaExterna: CopiaExterna{Detalhe: "Não configurado: atualmente os backups ficam apenas na própria VPS."}}
	dir := s.cfg.BackupDir
	if dir == "" {
		return b
	}
	b.Configurado = true
	ents, err := os.ReadDir(dir)
	if err != nil {
		b.Configurado = false
		return b
	}
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasPrefix(n, "nitrous-") || !strings.HasSuffix(n, ".dump") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		b.Recentes = append(b.Recentes, ArquivoBackup{Nome: n, Bytes: info.Size(), Em: info.ModTime(), Origem: origemDaCopia(n)})
	}
	sort.Slice(b.Recentes, func(i, j int) bool { return b.Recentes[i].Em.After(b.Recentes[j].Em) })
	// antes do corte em 14: muitas cópias de deploy não podem esconder a última agendada
	for _, a := range b.Recentes {
		if a.Origem == origemAgendada {
			b.UltimoAgendado = &a
			idade := s.Now().Sub(a.Em)
			h := int(idade.Hours())
			b.IdadeHoras, b.Atrasado = &h, idade >= limiteBackupAgendado+time.Hour // 36 h completas, como antes
			break
		}
	}
	if n := len(b.Recentes); n > 0 && b.UltimoAgendado == nil {
		// instalação nova ou agenda que nunca rodou: só cobra depois do mesmo prazo, contado da cópia mais antiga
		b.semAgendadaDesde = b.Recentes[n-1].Em
		b.Atrasado = s.Now().Sub(b.semAgendadaDesde) >= limiteBackupAgendado+time.Hour
	}
	if len(b.Recentes) > 14 {
		//texto:ok fatia de ArquivoBackup (ROB-33b: não é texto)
		b.Recentes = b.Recentes[:14]
	}
	if len(b.Recentes) > 0 {
		u := b.Recentes[0]
		b.Ultimo = &u
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "status.json")); err == nil {
		var st statusBackup
		if json.Unmarshal(raw, &st) == nil {
			if st.CopiaExterna != nil && st.CopiaExterna.Configurada {
				b.CopiaExterna = CopiaExterna{Configurada: true, UltimoOk: st.CopiaExterna.UltimoOk, Detalhe: "Cópia fora da VPS configurada."}
				b.CopiaExterna.Atrasada = s.copiaAtrasada(b.CopiaExterna)
			}
			if st.TesteRestauracao != nil {
				b.TesteRestauracao = &TesteRestauracao{Em: st.TesteRestauracao.Em, Ok: st.TesteRestauracao.Ok, Duracao: st.TesteRestauracao.Duracao}
			}
		}
	}
	return b
}

type Banco struct {
	Tamanho         int64            `json:"tamanho_bytes"`
	Conexoes        Conexoes         `json:"conexoes"`
	MaioresTabelas  []TabelaGrande   `json:"maiores_tabelas"`
	PorEmpresa      []EmpresaTamanho `json:"por_empresa" doc:"As 8 maiores (estimativa)"`
	ConsultasLentas []ConsultaLenta  `json:"consultas_lentas"`
	StatStatements  bool             `json:"pg_stat_statements" doc:"Falso: a extensão não está instalada; a lista fica vazia"`
	Versao          string           `json:"versao_postgres"`
	Backup          BackupStatus     `json:"backup"`
	Alertas         []Alerta         `json:"alertas"`
	// CD-29
	IndicesSemUso     []IndiceSemUso       `json:"indices_sem_uso" nullable:"false" doc:"Os 10 maiores índices nunca lidos"`
	EstatisticasDesde *time.Time           `json:"estatisticas_desde,omitempty" doc:"Última zeragem das estatísticas do banco"`
	Bloqueadas        []ConsultaBloqueada  `json:"consultas_bloqueadas" nullable:"false"`
	Crescimento       []CrescimentoEmpresa `json:"crescimento" nullable:"false" doc:"As 8 empresas que mais cresceram em até 30 dias"`
	CopiaGitHub       GitHubCopia          `json:"copia_github"`
	Rotina            RotinaConsole        `json:"rotina"`
	// tamanhos guarda a estimativa de todas as empresas, para o crescimento não precisar medir de novo
	tamanhos map[uuid.UUID]int64
}

func (s *Service) Banco(ctx context.Context) (Banco, error) {
	if _, err := s.Dono(ctx); err != nil {
		return Banco{}, err
	}
	out, err := s.banco(ctx)
	if err != nil {
		return out, err
	}
	out.CopiaGitHub, out.Rotina = s.copiaDoGitHub(), s.rotinasDoBanco()
	return out, s.diagnosticoBanco(ctx, &out)
}

func (s *Service) banco(ctx context.Context) (Banco, error) {
	out := Banco{MaioresTabelas: []TabelaGrande{}, PorEmpresa: []EmpresaTamanho{}, ConsultasLentas: []ConsultaLenta{}, Alertas: []Alerta{}}
	tam := s.tamanhos(ctx)
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT pg_database_size(current_database()), split_part(version(), ' ', 2),
			EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_stat_statements')`).Scan(&out.Tamanho, &out.Versao, &out.StatStatements); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT estado, total, maximo FROM app_console_conexoes()`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var est string
			var t, m int
			if err := rows.Scan(&est, &t, &m); err != nil {
				rows.Close()
				return err
			}
			out.Conexoes.Total += t
			out.Conexoes.Maximo = m
			if est == "active" {
				out.Conexoes.Ativas += t
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		tb, err := tx.Query(ctx, `SELECT tabela, bytes, linhas FROM app_console_maiores_tabelas(8)`)
		if err != nil {
			return err
		}
		for tb.Next() {
			var t TabelaGrande
			if err := tb.Scan(&t.Tabela, &t.Bytes, &t.Linhas); err != nil {
				tb.Close()
				return err
			}
			out.MaioresTabelas = append(out.MaioresTabelas, t)
		}
		tb.Close()
		if err := tb.Err(); err != nil {
			return err
		}
		if out.StatStatements {
			cl, err := tx.Query(ctx, `SELECT consulta, chamadas, media_ms, total_ms FROM app_console_consultas_lentas(8)`)
			if err != nil {
				return err
			}
			for cl.Next() {
				var c ConsultaLenta
				if err := cl.Scan(&c.Consulta, &c.Chamadas, &c.MediaMs, &c.TotalMs); err != nil {
					cl.Close()
					return err
				}
				out.ConsultasLentas = append(out.ConsultasLentas, c)
			}
			cl.Close()
			if err := cl.Err(); err != nil {
				return err
			}
		}
		// nomes das empresas maiores
		type par struct {
			id uuid.UUID
			b  int64
		}
		var ps []par
		var soma int64
		for id, b := range tam {
			ps = append(ps, par{id, b})
			soma += b
		}
		// desempate pelo id: com tamanhos iguais, a lista não muda de uma consulta para outra
		sort.Slice(ps, func(i, j int) bool {
			return ps[i].b > ps[j].b || ps[i].b == ps[j].b && ps[i].id.String() < ps[j].id.String()
		})
		if len(ps) > 8 {
			ps = ps[:8]
		}
		for _, p := range ps {
			var nome string
			if err := tx.QueryRow(ctx, `SELECT nome FROM app_console_tenants() WHERE id = $1`, p.id).Scan(&nome); err != nil {
				continue
			}
			f := 0.0
			if soma > 0 {
				f = float64(p.b) / float64(soma)
			}
			out.PorEmpresa = append(out.PorEmpresa, EmpresaTamanho{ID: p.id, Nome: nome, Bytes: p.b, Fracao: f})
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	out.tamanhos = tam
	out.Backup = s.backups()
	out.Alertas = s.alertasBanco(out)
	return out, nil
}

func (s *Service) copiaAtrasada(c CopiaExterna) bool {
	return c.Configurada && (c.UltimoOk == nil || s.Now().Sub(*c.UltimoOk) > limiteCopiaExterna)
}

func (s *Service) alertasBanco(b Banco) []Alerta {
	var a []Alerta
	if !b.Backup.Configurado {
		a = append(a, Alerta{Nivel: "atencao", Area: "banco", Titulo: "Backups não visíveis para o console", Detalhe: "A pasta de backups não está montada no contêiner da API (NITROUS_CONSOLE_BACKUP_DIR)."})
	} else if b.Backup.Ultimo == nil {
		a = append(a, Alerta{Nivel: "critico", Area: "banco", Titulo: tituloSemBackup, Detalhe: "A pasta de backups está vazia."})
	} else if b.Backup.Atrasado {
		detalhe := "Nenhum backup agendado foi encontrado; há somente cópias anteriores a uma atualização ou sob demanda, a mais antiga de " + br.DataHoraBREm(b.Backup.semAgendadaDesde) + "."
		if u := b.Backup.UltimoAgendado; u != nil {
			detalhe = "O último backup agendado foi em " + br.DataHoraBREm(u.Em) + ", há mais de 36 horas."
		}
		a = append(a, Alerta{Nivel: "critico", Area: "banco", Titulo: tituloBackupAtrasado, Detalhe: detalhe})
	}
	switch c := b.Backup.CopiaExterna; {
	case !c.Configurada:
		a = append(a, Alerta{Nivel: "atencao", Area: "banco", Titulo: tituloSemCopia, Detalhe: "Se a VPS for perdida, os backups serão perdidos junto. Configure o bucket R2."})
	case s.copiaAtrasada(c):
		detalhe := "Nenhuma cópia confirmada ainda."
		if c.UltimoOk != nil {
			detalhe = "A última cópia confirmada foi em " + br.DataHoraBREm(*c.UltimoOk) + "."
		}
		a = append(a, Alerta{Nivel: "critico", Area: "banco", Titulo: tituloCopiaAtrasada, Detalhe: detalhe + " Se a VPS for perdida agora, os dados posteriores serão perdidos."})
	}
	if b.Conexoes.Maximo > 0 && float64(b.Conexoes.Total)/float64(b.Conexoes.Maximo) > 0.8 {
		a = append(a, Alerta{Nivel: "atencao", Area: "banco", Titulo: "Conexões do banco acima de 80%", Detalhe: "Revise o limite de conexões."})
	}
	return a
}
