import { msgErro } from "../../lib/erro";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { api, useCan } from "../../lib/session";

type Props = { id: string; tipo: "venda" | "compra"; notaId?: string | null; podeGerar?: boolean };

export function NotaDaDevolucao({ id, tipo, notaId, podeGerar = true }: Props) {
  const can = useCan();
  const qc = useQueryClient();
  const gerar = useMutation({
    mutationFn: () => api.call(api.client.POST("/fiscal/nfe/de-devolucao", { body: { id, tipo } })),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["/devolucoes"] });
      qc.invalidateQueries({ queryKey: ["compra-devolucoes"] });
      qc.invalidateQueries({ queryKey: ["fiscal-notas"] });
    },
  });
  const nota = notaId ?? gerar.data?.id;
  if (nota) {
    return can("fiscal.notas.ver") && (
      <Link className="btn" to="/fiscal/nfe/$id" params={{ id: nota }}>Ver NF-e de devolução</Link>
    );
  }
  const erro = gerar.error;
  return podeGerar && can("fiscal.notas.criar") && (
    <div>
      <button className="btn" type="button" disabled={gerar.isPending} onClick={() => gerar.mutate()}>
        {gerar.isPending ? "Gerando rascunho…" : "Gerar NF-e de devolução"}
      </button>
      {erro && <p className="erro-txt" role="alert">{msgErro(erro, "Não foi possível gerar a NF-e de devolução.")}</p>}
    </div>
  );
}
