import { msgErro } from "../../lib/erro";
import { useQueryClient } from "@tanstack/react-query";
import { Envelope } from "@phosphor-icons/react";
import { useState } from "react";
import { api } from "../../lib/session";
import { Field, Input, Modal, useToast } from "../../ui/ui";
import { ROTA, type Tipo } from "./comum";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";

/** FIN-07: manda o recibo ou a fatura do lançamento por e-mail (PDF). Mesmo padrão do envio do Pix: vazio = e-mail do cadastro. */
export function EnvioDocumentoModal({ tipo, id, modelo, onClose }: { tipo: Tipo; id: string; modelo: "recibo" | "fatura"; onClose: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [para, setPara] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [erro, setErro] = useState("");
  useReiniciarAoTrocar(para, () => { setErro(""); });
  const base = ROTA[tipo];
  const enviar = async () => {
    setEnviando(true);
    setErro("");
    try {
      const r = await api.call(api.client.POST(`${base}/{id}/${modelo}/email` as "/financeiro/contas-a-receber/{id}/recibo/email", { params: { path: { id } }, body: { para: para.trim() || undefined } }));
      if (r.sem_email) toast("O envio de e-mail não está configurado neste ambiente.", "erro");
      else {
        toast(`${modelo === "fatura" ? "Fatura" : "Recibo"} enviado para ${r.para}.`);
        onClose();
      }
    } catch (e) {
      setErro(msgErro(e));
    } finally {
      // o histórico do lançamento muda mesmo quando o envio falha (a falha também é registrada)
      qc.invalidateQueries({ queryKey: [tipo, "envios", id] });
      setEnviando(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={modelo === "fatura" ? "Enviar fatura por e-mail" : "Enviar recibo por e-mail"}
      footer={
        <>
          <button className="btn" onClick={onClose}>
            Fechar
          </button>
          <button className="btn primary" onClick={enviar} disabled={enviando} data-testid="documento-enviar">
            <Envelope className="ic" /> Enviar por e-mail
          </button>
        </>
      }
    >
      <Field label="Destinatário" error={erro} hint="Vazio = o e-mail do cadastro. O PDF vai em anexo.">
        <Input value={para} onChange={(e) => setPara(e.target.value)} placeholder="cliente@exemplo.com.br" inputMode="email" data-testid="documento-para" />
      </Field>
    </Modal>
  );
}
