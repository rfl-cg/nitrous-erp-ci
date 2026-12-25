import { msgFixa } from "../../lib/erro";
import { escolherDocumento } from "../../lib/documentos";
import { api } from "../../lib/session";
import { linkWhatsApp } from "../../lib/whatsapp";
import { useToast } from "../../ui/ui";

/** «Mandar cópia ao cliente»: o link da proposta no mesmo compartilhar do sistema (M-15: WhatsApp, e-mail, copiar). Só no toque: nada sai sozinho. */
async function copiaAoCliente(id: string) {
  const p = await api.call(api.client.GET("/orcamentos/{id}", { params: { path: { id } } }));
  if (!p.link) return "Este link foi cancelado ou venceu. Abra o documento para gerar um novo.";
  const texto = `Olá! Segue o seu orçamento nº ${p.numero_orcamento ?? ""}: ${p.link}`;
  escolherDocumento({ texto, whatsapp: linkWhatsApp(p.cliente_telefone, texto) });
  return "";
}

/** A cópia de um orçamento com o erro já avisado: o botão «Cópia» da lista e o «Mandar cópia» do cartão «Pedido enviado». */
export function useMandarCopia() {
  const toast = useToast();
  return (id: string) =>
    void copiaAoCliente(id)
      .then((aviso) => aviso && toast(aviso, "erro"))
      .catch((e) => toast(msgFixa(e, "Não foi possível abrir o orçamento."), "erro"));
}
