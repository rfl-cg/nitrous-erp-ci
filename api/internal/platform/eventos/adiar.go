package eventos

import "time"

// Adiamento é a resposta de um consumidor que ainda não pode tratar o evento (janela de envio fechada, cota do dia esgotada): não é
// falha. A entrega volta à fila para a hora pedida e não gasta tentativa.
type Adiamento struct{ Ate time.Time }

func (a Adiamento) Error() string { return "entrega adiada até " + a.Ate.Format(time.RFC3339) }

// Adiar devolve o erro que um consumidor responde para receber o evento de novo na hora ate.
func Adiar(ate time.Time) error { return Adiamento{Ate: ate} }
