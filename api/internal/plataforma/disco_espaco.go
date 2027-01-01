package plataforma

// Previsão de disco e espaço ocupado (CD-27). Só leitura: mede e soma, não apaga nada.

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"math"
	"path/filepath"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	discoAlvoPct       = 90.0
	previsaoJanelaDias = 30      // a tendência recente; uma limpeza antiga não distorce a conta
	previsaoMinimo     = 7 * 24  // horas entre a primeira e a última medida
	previsaoMaximoDias = 2 * 365 // acima disso, o disco não está crescendo para efeito de planejamento
	medidaLimite       = 500_000 // entradas de uma pasta
	medidaPrazo        = 5 * time.Second
	medidaArquivosVale = 24 * time.Hour // os arquivos enviados podem ser muitos: uma contagem por dia
)

type pontoDisco struct {
	em  time.Time
	pct float64
}

// preverDisco ajusta uma reta às medidas (em ordem de tempo) e devolve em quantos dias o uso chega a 90%. Sem 7 dias de medidas, sem
// crescimento ou já acima de 90% (o alerta de disco cuida disso), não há previsão.
func preverDisco(p []pontoDisco) *int {
	if len(p) < previsaoMinimo/2 || p[len(p)-1].em.Sub(p[0].em) < previsaoMinimo*time.Hour {
		return nil
	}
	var sx, sy, sxx, sxy float64
	for _, v := range p {
		x := v.em.Sub(p[0].em).Hours() / 24
		sx, sy, sxx, sxy = sx+x, sy+v.pct, sxx+x*x, sxy+x*v.pct
	}
	n := float64(len(p))
	den := n*sxx - sx*sx
	atual := p[len(p)-1].pct
	if den <= 0 || atual >= discoAlvoPct {
		return nil
	}
	porDia := (n*sxy - sx*sy) / den
	if porDia <= 0 {
		return nil
	}
	dias := math.Ceil((discoAlvoPct - atual) / porDia)
	if dias > previsaoMaximoDias {
		return nil
	}
	d := max(1, int(dias))
	return &d
}

func previsaoDisco(ctx context.Context, tx pgx.Tx) (*int, error) {
	rows, err := tx.Query(ctx, `SELECT coletado_em, disco_usado::float / disco_total * 100 FROM plataforma_metricas
		WHERE resolucao = 'hora' AND disco_total > 0 AND disco_usado IS NOT NULL AND coletado_em >= now() - make_interval(days => $1) ORDER BY coletado_em`, previsaoJanelaDias)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var p []pontoDisco
	for rows.Next() {
		var v pontoDisco
		if err := rows.Scan(&v.em, &v.pct); err != nil {
			return nil, err
		}
		p = append(p, v)
	}
	return preverDisco(p), rows.Err()
}

type medidaPasta struct {
	bytes   int64
	parcial bool // parou no limite ou não abriu alguma subpasta: o total é um mínimo
	negado  bool // alguma subpasta sem permissão de leitura
	ok      bool
}

// medirPasta soma os arquivos comuns da pasta, sem seguir atalhos de dentro dela, com limite de entradas e de tempo.
func medirPasta(dir string, limite int, prazo time.Duration) medidaPasta {
	raiz, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return medidaPasta{}
	}
	m := medidaPasta{ok: true}
	parar := errors.New("limite da contagem")
	fim, vistos := time.Now().Add(prazo), 0
	err = filepath.WalkDir(raiz, func(caminho string, d fs.DirEntry, err error) error {
		if err != nil {
			if caminho == raiz {
				return err
			}
			m.parcial = true
			m.negado = m.negado || errors.Is(err, fs.ErrPermission)
			return nil // a subpasta que não abre fica de fora; o resto segue
		}
		if vistos++; vistos > limite || time.Now().After(fim) {
			return parar
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				m.bytes += info.Size()
			}
		}
		return nil
	})
	switch {
	case errors.Is(err, parar):
		m.parcial = true
	case err != nil:
		return medidaPasta{}
	}
	return m
}

type cachePasta struct {
	mu sync.Mutex
	em time.Time
	v  medidaPasta
}

// medir devolve a última contagem enquanto ela vale; a que falhou não é guardada.
func (c *cachePasta) medir(ctx context.Context, dir string, agora time.Time) medidaPasta {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.v.ok && agora.Sub(c.em) < medidaArquivosVale {
		return c.v
	}
	c.v, c.em = medirPasta(dir, medidaLimite, medidaPrazo), agora
	if !c.v.ok {
		slog.WarnContext(ctx, "console: não foi possível contar o espaço dos arquivos enviados")
	}
	return c.v
}

// EspacoServidor é uma linha do espaço em disco. Sem medida, não há número: o estado diz por quê.
type EspacoServidor struct {
	Chave    string `json:"chave" enum:"banco,arquivos,backups,demais"`
	Bytes    *int64 `json:"bytes,omitempty"`
	Estado   string `json:"estado" enum:"medido,parcial,nao_configurado,indisponivel,externo" doc:"externo: fica fora do servidor (armazenamento S3)"`
	Variavel string `json:"variavel,omitempty" doc:"Variável do servidor que falta, quando não configurado"`
	Motivo   string `json:"motivo,omitempty" enum:"sem_permissao,limite" doc:"Por que a contagem é parcial"`
}

func linhaEspaco(chave string, m medidaPasta) EspacoServidor {
	if !m.ok {
		return EspacoServidor{Chave: chave, Estado: "indisponivel"}
	}
	e := EspacoServidor{Chave: chave, Bytes: &m.bytes, Estado: "medido"}
	switch {
	case m.negado:
		e.Estado, e.Motivo = "parcial", "sem_permissao"
	case m.parcial:
		e.Estado, e.Motivo = "parcial", "limite"
	}
	return e
}

// espaco separa o que a API consegue medir; o restante do disco usado fica em «demais».
func (s *Service) espaco(ctx context.Context, a AmostraVPS, banco int64) []EspacoServidor {
	arquivos := EspacoServidor{Chave: "arquivos", Estado: "externo"}
	if s.col.storageDriver != "s3" {
		arquivos = linhaEspaco("arquivos", s.col.envios.medir(ctx, s.col.uploadDir, s.Now()))
	}
	backups := EspacoServidor{Chave: "backups", Estado: "nao_configurado", Variavel: "NITROUS_CONSOLE_BACKUP_DIR"}
	if s.cfg.BackupDir != "" {
		backups = linhaEspaco("backups", medirPasta(s.cfg.BackupDir, medidaLimite, medidaPrazo))
	}
	out := []EspacoServidor{linhaEspaco("banco", medidaPasta{bytes: banco, ok: true}), arquivos, backups}
	demais := EspacoServidor{Chave: "demais", Estado: "indisponivel"}
	switch {
	case a.Disponivel && a.DiscoUsado > 0:
		resto := a.DiscoUsado
		for _, e := range out {
			if e.Bytes != nil {
				resto -= *e.Bytes
			}
		}
		resto = max(0, resto)
		demais.Bytes, demais.Estado = &resto, "medido"
	case s.cfg.ProcDir == "":
		demais.Estado, demais.Variavel = "nao_configurado", "NITROUS_CONSOLE_PROC_DIR"
	}
	return append(out, demais)
}
