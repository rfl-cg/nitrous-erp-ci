import { msgErro } from "../../lib/erro";
import { Receipt } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { api } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { type Lanc } from "./comum";

/** FIN-05: item «Emitir nota de serviço» / «Ver nota» do ⋮ das contas a receber. Só monta com o menu aberto (consulta a nota na hora). */
export function ItemNotaServico({ lancamento, close }: { lancamento: Lanc; close: () => void }) {
  const nav = useNavigate();
  const toast = useToast();
  const id = lancamento.id;
  const estado = useQuery({
    queryKey: ["nota-do-recebimento", id],
    queryFn: () => api.call(api.client.GET("/financeiro/contas-a-receber/{id}/nota-servico", { params: { path: { id } } })),
    staleTime: 0,
  });
  const notaId = estado.data?.nota_id ?? null;
  const abrir = async () => {
    close();
    try {
      // TD-ERRO-LISTAS-d: se a consulta da nota falhou, confere de novo antes de emitir; sem isto o item oferecia emitir
      // uma nota que talvez já exista
      const existente = estado.isError && !estado.data ? ((await estado.refetch({ throwOnError: true })).data?.nota_id ?? null) : notaId;
      if (existente) return nav({ to: "/fiscal/nfse/$id", params: { id: existente } });
      const r = await api.call(api.client.POST("/financeiro/contas-a-receber/{id}/nota-servico", { params: { path: { id } } }));
      if (r.nota_id) nav({ to: "/fiscal/nfse/$id/editar", params: { id: r.nota_id } });
    } catch (e) {
      toast(msgErro(e, "Não foi possível emitir a nota de serviço."), "erro");
    }
  };
  return (
    <button className="it" onClick={abrir} disabled={estado.isLoading} data-testid="emitir-nota-servico">
      <Receipt className="ic" />
      {notaId ? "Ver nota" : "Emitir nota de serviço"}
    </button>
  );
}
