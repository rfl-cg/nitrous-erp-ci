package cadastros

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// A tag enum do HTTP repete AcoesEmMassa (a tag exige literal): este teste garante que os dois não se separam.
func TestEnumAcaoEmMassaIgualAAcoesExportadas(t *testing.T) {
	campo, ok := reflect.TypeOf(AcaoEmMassa{}).FieldByName("Acao")
	if !ok {
		t.Fatal("AcaoEmMassa sem o campo Acao")
	}
	doEnum := strings.Split(campo.Tag.Get("enum"), ",")
	exportadas := slices.Clone(AcoesEmMassa)
	slices.Sort(doEnum)
	slices.Sort(exportadas)
	if !slices.Equal(doEnum, exportadas) {
		t.Fatalf("tag enum %v diferente de AcoesEmMassa %v", doEnum, exportadas)
	}
}

func TestValidarAcaoEmMassaTransportadoraSemVendedor(t *testing.T) {
	if err := ValidarAcaoEmMassa(Transportadora, "trocar_vendedor"); err == nil || err.Error() != "Transportadoras não têm vendedor." {
		t.Fatalf("transportadora com vendedor: %v", err)
	}
	if err := ValidarAcaoEmMassa(Cliente, "trocar_vendedor"); err != nil {
		t.Fatalf("cliente com vendedor deveria passar: %v", err)
	}
	if err := ValidarAcaoEmMassa(Cliente, "apagar"); err == nil || err.Error() != "acao inválida: use ativar, inativar, trocar_vendedor ou excluir" {
		t.Fatalf("ação inválida: %v", err)
	}
}
