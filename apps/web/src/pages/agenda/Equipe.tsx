import { Check, UsersThree, X } from "@phosphor-icons/react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { api } from "../../lib/session";
import { Button, useToast } from "../../ui/ui";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { horaDe, type Item } from "./comum";
import { useRecarregarAgenda } from "./Formulario";

/** AG-08: atribuir tarefa, convidar para compromisso, aceitar ou recusar e ver quando a equipe está ocupada. */

export type PessoaEquipe = { id: string; nome: string };

/** Quem recebeu a tarefa ou foi convidado (fora o dono), na ordem em que o item os traz. */
export const idsDe = (it: Item | null | undefined, papel: "atribuido" | "participante") => (it?.participantes ?? []).filter((p) => p.papel === papel).map((p) => p.user_id);

const RESPOSTA: Record<string, { r: string; cls: string }> = {
  pendente: { r: "Pendente", cls: "s-wait" },
  aceito: { r: "Aceitou", cls: "s-ok" },
  recusado: { r: "Recusou", cls: "s-cancel" },
};

/** Escolha de pessoas da empresa: uma só («Atribuir a» da tarefa) ou várias («Convidar» do compromisso). */
export function SeletorEquipe({ pessoas, valor, onChange, unico, rotulo }: { pessoas: PessoaEquipe[]; valor: string[]; onChange: (v: string[]) => void; unico?: boolean; rotulo: string }) {
  const alterna = (id: string) => onChange(unico ? (valor.includes(id) ? [] : [id]) : valor.includes(id) ? valor.filter((x) => x !== id) : [...valor, id]);
  // `aria-label` nos botões: o seletor fica dentro de um `Field` (que é `<label>`) e o 1.º botão tomaria o rótulo como nome
  return (
    <div className="ag-chips" role="group" aria-label={rotulo} data-testid="agenda-equipe-seletor">
      {unico && <button type="button" aria-label="Nenhuma pessoa" aria-pressed={valor.length === 0} onClick={() => onChange([])} data-testid="agenda-equipe-ninguem">Nenhuma pessoa</button>}
      {pessoas.map((p) => (
        <button type="button" key={p.id} aria-label={p.nome} aria-pressed={valor.includes(p.id)} onClick={() => alterna(p.id)} data-testid={`agenda-equipe-pessoa`}>{p.nome}</button>
      ))}
    </div>
  );
}

const DE = 7 * 60; // a faixa mostra 07:00 às 20:00
const ATE = 20 * 60;

const minutosDe = (iso: string) => {
  const [h, m] = horaDe(iso).split(":").map(Number);
  return (h ?? 0) * 60 + (m ?? 0);
};

/** A faixa «Ocupado» de cada pessoa no dia em que se vai marcar (GET /agenda/disponibilidade). */
export function Ocupacao({ dia, ids, nomes }: { dia: string; ids: string[]; nomes: Record<string, string> }) {
  const chave = ids.join(",");
  const q = useQuery({
    queryKey: ["agenda", "disponibilidade", dia, chave],
    enabled: !!dia && ids.length > 0,
    queryFn: () => api.call(api.client.GET("/agenda/disponibilidade", { params: { query: { dia, pessoas: chave } } })),
    staleTime: 15_000,
  });
  if (!ids.length) return null;
  return (
    <div className="ag-ocup" data-testid="agenda-ocupacao" aria-live="polite">
      <div className="ag-ocup-h"><span>07h</span><span>11h</span><span>15h</span><span>20h</span></div>
      {(q.data?.pessoas ?? []).map((p) => (
        <div key={p.user_id} className="ag-ocup-l" data-testid="agenda-ocupacao-pessoa">
          <span className="nm">{nomes[p.user_id] ?? p.nome}</span>
          <span className="tr" aria-hidden="true">
            {p.faixas.map((f, i) => {
              const a = Math.max(DE, f.dia_todo ? DE : minutosDe(f.inicio));
              const b = Math.min(ATE, f.dia_todo ? ATE : minutosDe(f.fim) || ATE);
              return b > a ? <i key={i} style={{ left: `${((a - DE) / (ATE - DE)) * 100}%`, width: `${((b - a) / (ATE - DE)) * 100}%` }} /> : null;
            })}
          </span>
          <small>{p.faixas.length ? `Ocupado ${p.faixas.map((f) => (f.dia_todo ? "o dia todo" : `${horaDe(f.inicio)}–${horaDe(f.fim)}`)).join(", ")}` : "Livre"}</small>
        </div>
      ))}
      {q.isLoading && <small className="muted">Conferindo a agenda…</small>}
      {/* sem isto a falha deixava a faixa vazia, como se ninguém tivesse compromisso (TD-ERRO-LISTAS-e) */}
      <ErroOpcoes q={q} oque="a agenda da equipe" />
    </div>
  );
}

/** Quem participa do item e a resposta de cada um (o dono acompanha o andamento). */
export function Participantes({ item }: { item: Item }) {
  if (!item.participantes?.length) return null;
  return (
    <div className="ag-kv" data-testid="agenda-participantes">
      <UsersThree className="ic" />
      <div>
        {item.participantes.map((p) => (
          <div key={p.user_id} className="ag-part">
            <span>{p.nome}<small>{p.papel === "dono" ? "Dono" : p.papel === "atribuido" ? "Recebeu a tarefa" : "Convidado"}</small></span>
            {p.papel !== "dono" && <span className={`status ${RESPOSTA[p.resposta]?.cls ?? ""}`} data-testid="agenda-participante-resposta">{RESPOSTA[p.resposta]?.r ?? p.resposta}</span>}
          </div>
        ))}
      </div>
    </div>
  );
}

/** «Aceitar» e «Recusar» de quem recebeu a tarefa ou o convite (o dono é avisado no sino). */
export function RespostaConvite({ item, onResposta }: { item: Item; onResposta?: () => void }) {
  const toast = useToast();
  const recarregar = useRecarregarAgenda();
  const responde = useMutation({
    mutationFn: (resposta: "aceito" | "recusado") => api.call(api.client.POST("/agenda/itens/{id}/resposta", { params: { path: { id: item.id } }, body: { resposta } })).then(() => resposta),
    onSuccess: (r) => { recarregar(); toast(r === "aceito" ? "Você aceitou" : "Você recusou"); onResposta?.(); },
    onError: (e: Error) => toast(e.message || "Não foi possível responder.", "erro"),
  });
  if (!item.meu_papel) return null;
  const tarefa = item.meu_papel === "atribuido";
  return (
    <div className="ag-conv" data-testid="agenda-convite">
      <p>{item.minha_resposta === "pendente" ? `${item.dono_nome} ${tarefa ? "atribuiu esta tarefa a você." : "convidou você para este compromisso."}` : item.minha_resposta === "aceito" ? `Você aceitou ${tarefa ? "a tarefa" : "o convite"}.` : `Você recusou ${tarefa ? "a tarefa" : "o convite"}.`}</p>
      <div className="ag-conv-b">
        {item.minha_resposta !== "aceito" && <Button className="btn primary" carregando={responde.isPending} onClick={() => responde.mutate("aceito")} data-testid="agenda-aceitar"><Check className="ic" />Aceitar</Button>}
        {item.minha_resposta !== "recusado" && <Button className="btn" carregando={responde.isPending} onClick={() => responde.mutate("recusado")} data-testid="agenda-recusar"><X className="ic" />Recusar</Button>}
      </div>
    </div>
  );
}
