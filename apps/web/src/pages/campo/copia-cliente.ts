import { msgFixa } from "../../lib/erro";
import { escolherDocumento } from "../../lib/documentos";
import { api } from "../../lib/session";
import { linkWhatsApp } from "../../lib/whatsapp";
import { useToast } from "../../ui/ui";

/** «Mandar cópia ao cliente»: o link da proposta no mesmo compartilhar do sistema (M-15: WhatsApp, e-mail, copiar). Só no toque: nada sai sozinho. */
async function copiaAoCliente(id: string, telefone?: string) {
  const p = await api.call(api.client.GET("/orcamentos/{id}", { params: { path: { id } } }));
  if (!p.link) return "Este link foi cancelado ou expirou. Abra o documento para gerar um novo.";
  const texto = `Olá! Segue o seu orçamento nº ${p.numero_orcamento ?? ""}: ${p.link}`;
  escolherDocumento({ texto, whatsapp: linkWhatsApp(telefone || p.cliente_telefone, texto) });
  return "";
}

/**
 * A cópia de um orçamento com o erro já avisado: o botão «Cópia» da lista e o «Mandar cópia» do cartão «Pedido enviado».
 * `telefone`: o do cliente guardado no aparelho (celular antes do fixo, `telefoneDe`); sem ele vale o do orçamento.
 */
export function useMandarCopia() {
  const toast = useToast();
  return (id: string, telefone?: string) =>
    void copiaAoCliente(id, telefone)
      .then((aviso) => aviso && toast(aviso, "erro"))
      .catch((e) => toast(msgFixa(e, "Não foi possível abrir o orçamento."), "erro"));
}
