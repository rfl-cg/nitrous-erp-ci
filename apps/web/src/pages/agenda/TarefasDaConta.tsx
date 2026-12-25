import { CheckSquare } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { lazy, Suspense, useState } from "react";
import { api, useCan } from "../../lib/session";
import { ErroOpcoes, opcoesFalharam } from "../../ui/ErroCarregar";
import { diaLongo, tipoDe, type Item } from "./comum";
import type { OrigemAgenda } from "./AgendarRetorno";

const Detalhe = lazy(() => import("./Formulario").then((m) => ({ default: m.DetalheItem })));
const Formulario = lazy(() => import("./Formulario").then((m) => ({ default: m.FormularioItem })));

/**
 * «Tarefas desta conta» (AG-14): as tarefas e retornos da Agenda ligados a um lançamento, compra, produto ou nota, abertos e feitos.
 * Tocar numa tarefa abre o mesmo painel da Agenda. Não mostra nada (nem baixa o formulário) enquanto não houver tarefa.
 */
export function TarefasDaConta({ origemTipo, origemId }: { origemTipo: Exclude<OrigemAgenda, "" | "pedido" | "pessoa" | "visita">; origemId: string }) {
  const can = useCan();
  const [aberta, setAberta] = useState<Item | null>(null);
  const [editando, setEditando] = useState<Item | null>(null);
  const q = useQuery({
    queryKey: ["agenda", "origem", origemTipo, origemId],
    enabled: can("agenda.ver"),
    queryFn: () => api.call(api.client.GET("/agenda/origem", { params: { query: { origem_tipo: origemTipo, origem_id: origemId } } })),
  });
  const itens = q.data?.itens ?? [];
  // a consulta falhou (TD-ERRO-LISTAS-e): o quadro aparece com «Tentar de novo» em vez de sumir, como se não houvesse tarefa
  const falhou = opcoesFalharam(q);
  if (!itens.length && !falhou) return null;
  return (
    <section className="card" data-testid="tarefas-da-conta" style={{ padding: 16, marginTop: 16 }}>
      <h3 style={{ margin: "0 0 8px", fontSize: 15 }}>Tarefas desta conta</h3>
      <ErroOpcoes q={q} oque="as tarefas desta conta" />
      <ul style={{ listStyle: "none", margin: 0, padding: 0, display: "grid", gridTemplateColumns: "minmax(0, 1fr)", gap: 4 }}>
        {itens.map((it) => {
          const Icone = it.concluido ? CheckSquare : tipoDe(it.tipo).icone;
          return (
            <li key={it.id}>
              <button type="button" className="btn ghost" style={{ width: "100%", justifyContent: "flex-start", minHeight: 44, textAlign: "left" }} onClick={() => setAberta(it)}>
                <Icone className="ic" />
                <span style={{ flex: 1, minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", textDecoration: it.concluido ? "line-through" : undefined }}>{it.titulo}</span>
                <span className="muted" style={{ fontSize: "var(--fs-md)", flex: "none" }}>{it.concluido ? "Feita" : it.atrasado ? "Atrasada" : diaLongo(it.dia)}</span>
              </button>
            </li>
          );
        })}
      </ul>
      {(aberta || editando) && (
        <Suspense fallback={null}>
          <Detalhe item={aberta} onFechar={() => setAberta(null)} onEditar={(it) => { setAberta(null); setEditando(it); }} />
          <Formulario aberto={!!editando} onFechar={() => setEditando(null)} item={editando} />
        </Suspense>
      )}
    </section>
  );
}
