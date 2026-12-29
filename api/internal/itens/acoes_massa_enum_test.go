package itens

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// A tag enum do HTTP repete AcoesEmMassaItens (a tag exige literal): este teste garante que os dois não se separam.
func TestEnumAcaoEmMassaItensIgualAAcoesExportadas(t *testing.T) {
	campo, ok := reflect.TypeOf(AcaoEmMassaItens{}).FieldByName("Acao")
	if !ok {
		t.Fatal("AcaoEmMassaItens sem o campo Acao")
	}
	doEnum := strings.Split(campo.Tag.Get("enum"), ",")
	exportadas := slices.Clone(AcoesEmMassaItens)
	slices.Sort(doEnum)
	slices.Sort(exportadas)
	if !slices.Equal(doEnum, exportadas) {
		t.Fatalf("tag enum %v diferente de AcoesEmMassaItens %v", doEnum, exportadas)
	}
}

func TestValidarAcaoEmMassaItens(t *testing.T) {
	for _, a := range AcoesEmMassaItens {
		if err := ValidarAcaoEmMassaItens(a); err != nil {
			t.Fatalf("%s deveria ser aceita: %v", a, err)
		}
	}
	err := ValidarAcaoEmMassaItens("apagar")
	if err == nil || err.Error() != "acao inválida: use ativar, inativar, trocar_grupo, ajustar ou excluir" {
		t.Fatalf("mensagem: %v", err)
	}
}
