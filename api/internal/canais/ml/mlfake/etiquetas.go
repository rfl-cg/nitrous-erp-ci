package mlfake

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"strings"

	"nitrous/api/internal/platform/falsos"
)

// Etiquetas do Mercado Envios falso (CV-10): estado do envio em GET /shipments/{id} e GET /shipment_labels. Fica neste arquivo para
// não colidir com o resto do servidor falso. Os métodos de cenário podem ser chamados de qualquer goroutine.

// etiquetasFake guarda o status do envio por id do envio (padrão: ready_to_ship / ready_to_print) e o que o próximo pedido de
// etiqueta deve recusar. Os métodos status/substatus são chamados com s.mu já travado.
type etiquetasFake struct {
	envios map[string][2]string // envio -> {status, substatus}
	// recusa: a próxima chamada de etiquetas que o canal recusa (400); gasta uma vez só
	recusa falsos.Falhas
	// recusarEnvio: o envio que o canal recusa sempre nas etiquetas (envio -> mensagem), mesmo o resto estando liberado
	recusarEnvio map[string]string
	// extra: bytes de enchimento no fim do PDF/ZPL (para testar o limite de tamanho)
	extra int
	// ids dos envios das últimas chamadas de etiqueta, na ordem
	pedidos [][]string
}

func (e *etiquetasFake) par(envio string) [2]string {
	if v, ok := e.envios[envio]; ok {
		return v
	}
	return [2]string{"ready_to_ship", "ready_to_print"}
}
func (e *etiquetasFake) status(envio string) string    { return e.par(envio)[0] }
func (e *etiquetasFake) substatus(envio string) string { return e.par(envio)[1] }

// DefinirEnvio muda o status e o substatus do envio (id do envio, ex.: «S2000008122998100»).
func (s *Servidor) DefinirEnvio(envio, status, substatus string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.etq.envios == nil {
		s.etq.envios = map[string][2]string{}
	}
	s.etq.envios[envio] = [2]string{status, substatus}
}

// RecusarEtiquetas faz a próxima chamada de etiquetas responder 400 com a mensagem.
func (s *Servidor) RecusarEtiquetas(msg string) { s.etq.recusa.RecusarProxima(msg) }

// RecusarEtiquetaDoEnvio faz toda chamada de etiquetas que inclua o envio responder 400 com a mensagem (o envio continua «liberado» na consulta).
func (s *Servidor) RecusarEtiquetaDoEnvio(envio, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.etq.recusarEnvio == nil {
		s.etq.recusarEnvio = map[string]string{}
	}
	if msg == "" {
		delete(s.etq.recusarEnvio, envio)
		return
	}
	s.etq.recusarEnvio[envio] = msg
}

// EtiquetaGrande acrescenta n bytes de enchimento ao arquivo de etiquetas (PDF depois do %%EOF; ZPL como comentário).
func (s *Servidor) EtiquetaGrande(n int) { s.mu.Lock(); s.etq.extra = n; s.mu.Unlock() }

// EnviosEtiquetados devolve os ids de envio de cada chamada de etiquetas, na ordem das chamadas.
func (s *Servidor) EnviosEtiquetados() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]string(nil), s.etq.pedidos...)
}

// GET /shipment_labels?shipment_ids=a,b&response_type=pdf|zpl2
func (s *Servidor) shipmentLabels(w http.ResponseWriter, r *http.Request) {
	if !s.autoriza(w, r, "labels") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if msg := s.etq.recusa.Recusada(); msg != "" {
		erroML(w, http.StatusBadRequest, "bad_request", msg)
		return
	}
	ids := strings.Split(r.URL.Query().Get("shipment_ids"), ",")
	if len(ids) == 0 || ids[0] == "" || len(ids) > 50 {
		erroML(w, http.StatusBadRequest, "bad_request", "shipment_ids must have between 1 and 50 ids")
		return
	}
	for _, id := range ids {
		if _, ok := s.pedidos.Obter(strings.TrimPrefix(id, "S")); !ok {
			erroML(w, http.StatusNotFound, "not_found", "Shipment "+id+" not found")
			return
		}
		if msg, ok := s.etq.recusarEnvio[id]; ok {
			erroML(w, http.StatusBadRequest, "bad_request", msg)
			return
		}
		if p := s.etq.par(id); p[0] != "ready_to_ship" || p[1] == "invoice_pending" {
			erroML(w, http.StatusBadRequest, "bad_request", "Shipment "+id+" is not ready to print")
			return
		}
	}
	s.etq.pedidos = append(s.etq.pedidos, ids)
	if r.URL.Query().Get("response_type") == "zpl2" {
		var txt bytes.Buffer
		for _, id := range ids {
			fmt.Fprintf(&txt, "^XA^FO40,40^FDEnvio %s^FS^XZ\n", id)
		}
		var z bytes.Buffer
		zw := zip.NewWriter(&z)
		f, _ := zw.Create("Etiqueta de envio.txt")
		_, _ = f.Write(txt.Bytes())
		if s.etq.extra > 0 {
			_, _ = f.Write(append([]byte("^FX"), bytes.Repeat([]byte("x"), s.etq.extra)...))
		}
		_ = zw.Close()
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(z.Bytes())
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	pdf := pdfMinimo(ids)
	if s.etq.extra > 0 {
		pdf = append(pdf, bytes.Repeat([]byte(" "), s.etq.extra)...)
	}
	_, _ = w.Write(pdf)
}

// pdfMinimo monta um PDF válido de uma página por etiqueta, só para o teste conferir o arquivo (cabeçalho, páginas e ids).
func pdfMinimo(ids []string) []byte {
	var b bytes.Buffer
	var offs []int
	obj := func(corpo string) {
		offs = append(offs, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offs), corpo)
	}
	b.WriteString("%PDF-1.4\n")
	kids := make([]string, len(ids))
	for i := range ids {
		kids[i] = fmt.Sprintf("%d 0 R", 3+i*2)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(ids)))
	for i, id := range ids {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Contents %d 0 R >>", 4+i*2))
		stream := fmt.Sprintf("BT /F1 12 Tf 20 200 Td (Envio %s) Tj ET", id)
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offs)+1, xref)
	return b.Bytes()
}
