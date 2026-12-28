import { useNavigate } from "@tanstack/react-router";
import { ehStatus, msgErroSimples } from "../../lib/erro";
import { api, useCan } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { resumoEmissao } from "../fiscal/emissao";

/**
 * «Emitir nota» de uma venda (tela da venda e ⋮ da lista): usa a NF-e desta venda (cria o rascunho se não houver) e
 * envia à SEFAZ; o resultado fica na própria nota. Quem não pode emitir só fica com o rascunho.
 */
export function useEmitirNotaDaVenda() {
  const can = useCan();
  const toast = useToast();
  const nav = useNavigate();
  const erro = (e: unknown) => toast(msgErroSimples(e, "Não foi possível emitir a nota agora."), "erro");
  return async (pedidoId: string) => {
    try {
      let notaId: string;
      try {
        notaId = (await api.call(api.client.POST("/fiscal/nfe/de-venda", { body: { pedido_id: pedidoId } }))).id;
      } catch (e) {
        if (!ehStatus(e, 409)) throw e;
        const l = await api.call(api.client.GET("/fiscal/nfe", { params: { query: { pedido_id: pedidoId, per_page: 20 } } }));
        const existente = l.items.find((x) => x.status === "rascunho" || x.status === "rejeitada") ?? l.items.find((x) => x.status !== "cancelada" && x.status !== "denegada" && x.status !== "inutilizada");
        if (!existente) throw e;
        if (!existente.editavel) {
          toast(`Esta venda já tem a NF-e nº ${existente.numero} (${existente.status}).`);
          nav({ to: "/fiscal/nfe/$id", params: { id: existente.id } });
          return;
        }
        notaId = existente.id;
      }
      if (can("fiscal.notas.emitir")) {
        // se faltar algo (ex.: código IBGE do destinatário), o rascunho fica salvo e o aviso aparece na nota para corrigir
        try {
          const n = await api.call(api.client.POST("/fiscal/nfe/{id}/emitir", { params: { path: { id: notaId } } }));
          const r = resumoEmissao(n, "NF-e");
          toast(r.texto, r.erro ? "erro" : undefined);
        } catch (e) {
          erro(e);
        }
      } else toast("Rascunho da NF-e criado. Solicite a um usuário com permissão de emissão o envio à SEFAZ.");
      nav({ to: "/fiscal/nfe/$id", params: { id: notaId } });
    } catch (e) {
      erro(e);
    }
  };
}

/** «Ver no financeiro» de uma venda: abre as contas a receber dela; sem lançamento na situação atual, explica. */
export function useVerNoFinanceiroDaVenda() {
  const toast = useToast();
  const nav = useNavigate();
  return (pedidoId: string, lancaFinanceiro: boolean) =>
    lancaFinanceiro
      ? void nav({ to: "/financeiro/contas-a-receber", search: { origem: "venda", origem_id: pedidoId } as never })
      : toast("Esta situação não lança no financeiro. Altere para uma que lance para gerar as contas a receber.");
}
