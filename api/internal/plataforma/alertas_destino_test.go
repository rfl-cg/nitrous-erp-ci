package plataforma

import "testing"

// as origens montadas por função: mudou o texto do alerta, o destino precisa acompanhar
func TestDestinoDosAlertasDeEmpresas(t *testing.T) {
	casos := map[string]Alerta{
		"#custos":      alertaPlanoPrejuizo("fila de senha errada"),
		"#integracoes": alertaIntegracoes(2),
		"#seguranca":   alertaBloqueios(1),
		"#filas":       alertaFilaComErro(3, "Mensagens"),
	}
	for tela, a := range casos {
		if tem := telaDoAlertaDeEmpresas(chaveAlerta(a)); tem != tela {
			t.Errorf("%q: destino %q, esperado %q", a.Titulo, tem, tela)
		}
	}
}
