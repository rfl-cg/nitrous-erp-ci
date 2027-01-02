package plataforma

// CD-29: «Fazer backup agora» e «Testar restauração». O console não executa nada no servidor: só deixa um pedido numa pasta que o
// script deploy/backup/atender-pedidos.sh lê. Sem o script instalado (sem o sinal de vida dele), o pedido é recusado: a tela nunca
// diz que um backup começou quando ninguém vai atendê-lo.
//
// Pasta (NITROUS_CONSOLE_PEDIDOS_DIR):
//   pedidos/<tipo>.json            escrito pela API (uma vez: O_EXCL), apagado pelo script ao começar
//   retorno/rotina.json            sinal de vida do script, a cada execução
//   retorno/andamento-<tipo>.json  o script grava antes de apagar o pedido
//   retorno/resultado-<tipo>.json  resultado da última execução
// O script nunca usa o conteúdo do pedido: só a existência de um de dois nomes fixos.

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/rede"
)

const (
	rotinaBackup      = "backup"
	rotinaRestauracao = "restauracao"
	// rotinaViva: o script roda de minuto em minuto; sem sinal por mais que isto, ele não está atendendo.
	rotinaViva = 5 * time.Minute
	// intervaloSobDemanda é o mesmo do script do servidor, que também o confere.
	intervaloSobDemanda = 30 * time.Minute
	codigoIntervalo     = "intervalo-minimo"

	codigoRotinaAusente = "rotina-nao-instalada"
	codigoPedidoAberto  = "pedido-ja-registrado"
	msgRotinaAusente    = "A rotina que executa backups sob demanda não está instalada neste servidor. Nenhum pedido foi registrado."
	msgPedidoAberto     = "Já há um pedido deste tipo aguardando ou em execução."
)

var nomesDasRotinas = map[string]string{rotinaBackup: "Backup sob demanda", rotinaRestauracao: "Teste de restauração sob demanda"}

type PedidoDeRotina struct {
	Tipo         string     `json:"tipo" enum:"backup,restauracao"`
	Situacao     string     `json:"situacao" enum:"nenhum,aguardando,em_execucao"`
	PedidoEm     *time.Time `json:"pedido_em,omitempty"`
	UltimoEm     *time.Time `json:"ultimo_em,omitempty" doc:"Fim da última execução pedida"`
	UltimoOk     bool       `json:"ultimo_ok"`
	UltimaDurMin int        `json:"ultima_duracao_segundos,omitempty"`
}

type RotinaConsole struct {
	Instalada bool             `json:"instalada" doc:"O script do servidor deu sinal de vida nos últimos 5 minutos"`
	SinalEm   *time.Time       `json:"sinal_em,omitempty"`
	Pedidos   []PedidoDeRotina `json:"pedidos" nullable:"false"`
}

type arquivoRotina struct {
	Em      time.Time `json:"em"`
	Ok      bool      `json:"ok"`
	Duracao int       `json:"duracao_segundos"`
}

// lerArquivoRotina lê um dos arquivos pequenos da pasta; ausente ou ilegível = falso.
func lerArquivoRotina(caminho string) (arquivoRotina, bool) {
	var a arquivoRotina
	f, err := os.Open(caminho)
	if err != nil {
		return a, false
	}
	defer f.Close()
	return a, rede.LerJSON(f, 4<<10, &a) == nil && !a.Em.IsZero()
}

func (s *Service) arquivoDoPedido(tipo string) string {
	return filepath.Join(s.cfg.PedidosDir, "pedidos", tipo+".json")
}

func (s *Service) arquivoDoRetorno(nome string) string {
	return filepath.Join(s.cfg.PedidosDir, "retorno", nome+".json")
}

func (s *Service) rotinasDoBanco() RotinaConsole {
	out := RotinaConsole{Pedidos: []PedidoDeRotina{}}
	for _, tipo := range []string{rotinaBackup, rotinaRestauracao} {
		p := PedidoDeRotina{Tipo: tipo, Situacao: "nenhum"}
		if s.cfg.PedidosDir != "" {
			if a, ok := lerArquivoRotina(s.arquivoDoPedido(tipo)); ok {
				p.Situacao, p.PedidoEm = "aguardando", &a.Em
			}
			if a, ok := lerArquivoRotina(s.arquivoDoRetorno("andamento-" + tipo)); ok {
				p.Situacao, p.PedidoEm = "em_execucao", &a.Em
			}
			if a, ok := lerArquivoRotina(s.arquivoDoRetorno("resultado-" + tipo)); ok {
				p.UltimoEm, p.UltimoOk, p.UltimaDurMin = &a.Em, a.Ok, a.Duracao
			}
		}
		out.Pedidos = append(out.Pedidos, p)
	}
	if s.cfg.PedidosDir != "" {
		if a, ok := lerArquivoRotina(s.arquivoDoRetorno("rotina")); ok {
			out.SinalEm = &a.Em
			out.Instalada = s.Now().Sub(a.Em) <= rotinaViva
		}
	}
	return out
}

type PedirRotinaEntrada struct {
	Tipo   string `json:"tipo" enum:"backup,restauracao"`
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
}

// PedirRotina registra o pedido, uma vez: o arquivo é criado com O_EXCL dentro da transação da auditoria.
func (s *Service) PedirRotina(ctx context.Context, in PedirRotinaEntrada) (RotinaConsole, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return RotinaConsole{}, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return RotinaConsole{}, err
	}
	nome, ok := nomesDasRotinas[in.Tipo]
	if !ok {
		return RotinaConsole{}, apperr.Invalid(map[string]string{"tipo": "Escolha backup ou teste de restauração."})
	}
	if !s.rotinasDoBanco().Instalada {
		return RotinaConsole{}, apperr.ConflictCode(codigoRotinaAusente, msgRotinaAusente)
	}
	if in.Tipo == rotinaBackup {
		if a, ok := lerArquivoRotina(s.arquivoDoRetorno("resultado-" + in.Tipo)); ok && a.Ok && s.Now().Sub(a.Em) < intervaloSobDemanda {
			return RotinaConsole{}, apperr.ConflictCode(codigoIntervalo, "O último backup sob demanda terminou há menos de 30 minutos. Nenhum pedido foi registrado.")
		}
	}
	criado := false
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		acao := "banco.pedir_backup" // por extenso: a guarda dos nomes do registro lê as ações no código
		if in.Tipo == rotinaRestauracao {
			acao = "banco.pedir_restauracao"
		}
		if err := s.auditarTx(ctx, tx, d, Acao{Nome: acao, AlvoTipo: "banco", AlvoNome: nome, Motivo: motivo}); err != nil {
			return err
		}
		if err := criarPedido(s.arquivoDoPedido(in.Tipo), s.Now()); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return apperr.ConflictCode(codigoPedidoAberto, msgPedidoAberto)
			}
			return apperr.ConflictCode(codigoRotinaAusente, "A pasta de pedidos não aceita gravação. Nenhum pedido foi registrado.")
		}
		criado = true
		// o script grava o andamento antes de apagar o pedido anterior: conferir depois de criar não deixa passar os dois
		if _, ok := lerArquivoRotina(s.arquivoDoRetorno("andamento-" + in.Tipo)); ok {
			return apperr.ConflictCode(codigoPedidoAberto, msgPedidoAberto)
		}
		return nil
	})
	if err != nil {
		if criado {
			_ = os.Remove(s.arquivoDoPedido(in.Tipo))
		}
		return RotinaConsole{}, err
	}
	return s.rotinasDoBanco(), nil
}

func criarPedido(caminho string, em time.Time) error {
	f, err := os.OpenFile(caminho, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	err = json.NewEncoder(f).Encode(arquivoRotina{Em: em.UTC()})
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = os.Remove(caminho)
	}
	return err
}
