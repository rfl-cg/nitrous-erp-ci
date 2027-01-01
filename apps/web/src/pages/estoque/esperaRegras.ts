// Regras da lista de espera (EST-08), as mesmas no computador e no celular (CEL-12): filtros, situações, o aviso e o
// cancelamento. O estado mora no `EstadoDaTela` para sobreviver à troca de vista (aparelho girado, janela estreitada).
import { type Schemas } from "@nitrous/api-client";
import { useQueryClient } from "@tanstack/react-query";
import { msgErroSimples } from "../../lib/erro";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { api, useCan, useMe } from "../../lib/session";
import { linkWhatsApp } from "../../lib/whatsapp";
import { useConfirm, useToast } from "../../ui/ui";

export type Espera = Schemas["EsperaItem"];
type Escolha = { id: string; nome: string };
export type SituacaoEspera = "" | "aberta" | "avisada" | "atendida" | "cancelada";

export const STATUS_ESPERA: Record<string, { l: string; c: string }> = {
  aberta: { l: "Aguardando", c: "s-wait" },
  avisada: { l: "Aviso pendente", c: "s-ok" },
  atendida: { l: "Avisada", c: "s-draft" },
  cancelada: { l: "Cancelada", c: "s-cancel" },
};

export const whatsDaEspera = (e: Espera) => linkWhatsApp(e.cliente_fone, `Olá, ${e.cliente_nome}! O produto ${e.item_nome}, para o qual você solicitou aviso, já está disponível.`);

/** `protegido`: a confirmação espera o toque assentar (celular). */
export function useListaEsperaRegras(protegido: boolean) {
  const can = useCan();
  const me = useMe();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node: confirmNode } = useConfirm();
  const [produto, setProduto] = useEstadoDaTela<Escolha | null>("espera:produto", null);
  const [cliente, setCliente] = useEstadoDaTela<Escolha | null>("espera:cliente", null);
  const [minhas, setMinhas] = useEstadoDaTela("espera:minhas", false);
  const [status, setStatus] = useEstadoDaTela<SituacaoEspera>("espera:status", "");
  const [ocupado, setOcupado] = useEstadoDaTela("espera:ocupado", "");
  const pode = can("vendas.orcamentos.criar|vendas.vendas.criar|estoque.ajustes.criar");
  const filtros = { item_id: produto?.id, cliente_id: cliente?.id, vendedor_id: minhas ? me.data?.user_id : undefined, status: status || undefined };

  const agir = async (e: Espera, acao: "avisei" | "cancelar") => {
    if (acao === "cancelar" && !(await confirm("Cancelar a espera?", `A espera de ${e.cliente_nome} por ${e.item_nome} será cancelada. Nenhum aviso é enviado.`, "Cancelar espera", true, undefined, protegido))) return;
    setOcupado(e.id + acao);
    try {
      await api.call(api.client.POST(acao === "avisei" ? "/lista-espera/{id}/avisei" : "/lista-espera/{id}/cancelar", { params: { path: { id: e.id } } }));
      await Promise.all([["lista-espera"], ["lista-espera-cel"]].map((queryKey) => qc.invalidateQueries({ queryKey })));
      toast(acao === "avisei" ? "Marcado como avisado." : "Espera cancelada.");
    } catch (er) {
      toast(msgErroSimples(er, "Não foi possível concluir agora."), "erro");
    } finally {
      setOcupado("");
    }
  };

  return { produto, setProduto, cliente, setCliente, minhas, setMinhas, status, setStatus, filtros, ocupado, pode, agir, confirmNode };
}
