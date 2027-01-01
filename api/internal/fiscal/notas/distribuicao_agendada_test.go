package notas

import (
	"errors"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

func TestRodadaConsultaCheckIn(t *testing.T) {
	falhaRodada := errors.New("não foi possível listar as lojas")
	for _, caso := range []struct {
		nome   string
		rodada RodadaConsulta
		falha  bool
	}{
		{"sem lojas", RodadaConsulta{}, false},
		{"sem tentativas", RodadaConsulta{Elegiveis: 3, Esperando: 1, Ocupadas: 1, Bloqueadas: 1}, false},
		{"falha parcial", RodadaConsulta{Elegiveis: 2, Consultadas: 2, ComErro: 1}, false},
		{"todas as tentativas falharam", RodadaConsulta{Elegiveis: 3, Esperando: 1, Consultadas: 1, ComErro: 2}, true},
		{"todas recusadas", RodadaConsulta{Elegiveis: 2, Consultadas: 2, ComErro: 2, Recusadas: 2}, false},
		{"recusada e erro real", RodadaConsulta{Elegiveis: 2, Consultadas: 2, ComErro: 2, Recusadas: 1}, true},
		{"uma recusada e uma boa", RodadaConsulta{Elegiveis: 2, Consultadas: 2, ComErro: 1, Recusadas: 1}, false},
		{"todas com erro real", RodadaConsulta{Elegiveis: 2, Consultadas: 2, ComErro: 2}, true},
		{"SEFAZ indisponível, 1ª rodada", RodadaConsulta{Elegiveis: 2, Consultadas: 2, ComErro: 2, Indisponiveis: 2, IndispRepetidas: 0}, false},
		{"SEFAZ indisponível, 2ª rodada seguida", RodadaConsulta{Elegiveis: 2, Consultadas: 2, ComErro: 2, Indisponiveis: 2, IndispRepetidas: 2}, true},
		{"indisponível em parte das lojas", RodadaConsulta{Elegiveis: 2, Consultadas: 2, ComErro: 1, Indisponiveis: 1, IndispRepetidas: 0}, false},
		{"limitada pela SEFAZ (656)", RodadaConsulta{Elegiveis: 1, Consultadas: 1, ComErro: 1, Limitadas: 1}, false},
		{"falha da rodada", RodadaConsulta{falhaRodada: falhaRodada}, true},
	} {
		t.Run(caso.nome, func(t *testing.T) {
			err := caso.rodada.erroCheckIn()
			if (err != nil) != caso.falha {
				t.Fatalf("erro do check-in: %v, esperava falha: %t", err, caso.falha)
			}
			if caso.rodada.falhaRodada != nil && err != falhaRodada {
				t.Fatalf("erro original da rodada perdido: %v", err)
			}
		})
	}
}

func TestCodigoDaFalhaDaConsulta(t *testing.T) {
	if codigoDe(comCodigo(apperr.Conflict("SEFAZ 656"), codigoDFeRecusa)) != codigoDFeRecusa {
		t.Fatal("o código devia ser marcado")
	}
	semChave := comCodigo(&apperr.Error{Kind: apperr.KindInvalid, Msg: "x", Code: CodigoSemChaveFiscal}, codigoDFeRecusa)
	if codigoDe(semChave) != CodigoSemChaveFiscal {
		t.Fatal("código existente (chave do servidor ausente) não pode ser trocado: é erro real")
	}
	if codigoDe(errors.New("banco")) != "" || codigoDe(comCodigo(errors.New("banco"), codigoDFeRecusa)) != "" || codigoDe(nil) != "" {
		t.Fatal("erro comum continua sem código (erro real)")
	}
}
