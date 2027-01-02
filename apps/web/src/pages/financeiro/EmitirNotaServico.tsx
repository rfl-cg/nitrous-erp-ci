import { msgErro } from "../../lib/erro";
import { Receipt } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { api } from "../../lib/session";
import { useAcaoUnicaDaTela } from "../../lib/estado-da-tela";
import { useToast } from "../../ui/ui";
import { type Lanc } from "./comum";

/** Gancho compartilhado de emissão/abertura de NFS-e de uma conta a receber (computador e celular). */
export function useNotaServicoDoRecebimento(id: string, enabled = true) {
  const nav = useNavigate();
  const toast = useToast();
  // erro-silencioso: se falhar, `abrir` refaz a consulta com throwOnError antes de emitir (evita emitir nota duplicada)
  const estado = useQuery({
    queryKey: ["nota-do-recebimento", id],
    enabled,
    queryFn: () => api.call(api.client.GET("/financeiro/contas-a-receber/{id}/nota-servico", { params: { path: { id } } })),
    staleTime: 0,
  });
  const notaId = estado.data?.nota_id ?? null;
  const { executar: abrir, ocupado } = useAcaoUnicaDaTela(`fin-nfse:${id}`, async () => {
    try {
      const existente = estado.isError && !estado.data ? ((await estado.refetch({ throwOnError: true })).data?.nota_id ?? null) : notaId;
      if (existente) {
        void nav({ to: "/fiscal/nfse/$id", params: { id: existente } });
        return;
      }
      const r = await api.call(api.client.POST("/financeiro/contas-a-receber/{id}/nota-servico", { params: { path: { id } } }));
      if (r.nota_id) void nav({ to: "/fiscal/nfse/$id/editar", params: { id: r.nota_id } });
    } catch (e) {
      toast(msgErro(e, "Não foi possível emitir a nota de serviço."), "erro");
    }
  });
  return { notaId, carregando: estado.isLoading || ocupado, abrir };
}

/** FIN-05: item «Emitir nota de serviço» / «Ver nota» do ⋮ das contas a receber. Só monta com o menu aberto (consulta a nota na hora). */
export function ItemNotaServico({ lancamento, close }: { lancamento: Lanc; close: () => void }) {
  const { notaId, carregando, abrir } = useNotaServicoDoRecebimento(lancamento.id, true);
  return (
    <button
      className="it"
      onClick={() => {
        close();
        void abrir();
      }}
      disabled={carregando}
      data-testid="emitir-nota-servico"
    >
      <Receipt className="ic" />
      {notaId ? "Ver nota" : "Emitir nota de serviço"}
    </button>
  );
}
