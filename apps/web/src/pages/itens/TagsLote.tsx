import { msgErroSimples } from "../../lib/erro";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { useTagsProduto } from "../marketing/Etiquetas";

// Menu de «Tags» da ação em lote da lista de produtos (TAG-01): acrescenta ou retira uma tag dos produtos marcados.
export function MenuTagsLote({ ids, fechar, aoFeito }: { ids: string[]; fechar: () => void; aoFeito: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const tags = useTagsProduto(true);
  const lista = tags.data?.items ?? [];
  const aplicar = useMutation({
    mutationFn: (v: { tag: string; acao: "adicionar" | "retirar" }) =>
      api.call(api.client.POST("/produtos/tags/em-massa", { body: { ids, [v.acao]: [v.tag] } })),
    onSuccess: (r, v) => {
      toast(`Tag ${v.acao === "adicionar" ? "acrescentada em" : "retirada de"} ${r.afetados} ${r.afetados === 1 ? "produto" : "produtos"}`);
      aoFeito();
      void qc.invalidateQueries({ queryKey: ["produtos"] }); // chave-dinamica: [rota, "lista", …] em itens/ItensLista.tsx (rota = produtos)
    },
    onError: (e) => toast(msgErroSimples(e, "Não foi possível concluir."), "erro"),
  });
  if (!lista.length) return <div style={{ padding: "8px 12px" }} role="status">{tags.isSuccess ? "Cadastre tags na ficha de um produto." : "Carregando tags…"}</div>;
  return (
    <div style={{ maxHeight: 300, overflow: "auto" }}>
      {(["adicionar", "retirar"] as const).map((acao) => (
        <div key={acao}>
          <div className="h">{acao === "adicionar" ? "Acrescentar tag" : "Retirar tag"}</div>
          {lista.map((t) => (
            <button key={t.id} className="it" disabled={aplicar.isPending} onClick={() => (fechar(), aplicar.mutate({ tag: t.id, acao }))}>
              {t.nome}
            </button>
          ))}
        </div>
      ))}
    </div>
  );
}
