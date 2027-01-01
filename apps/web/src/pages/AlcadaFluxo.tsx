import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErro } from "../lib/erro";
import { dataHoraBR } from "../lib/format";
import { api } from "../lib/session";
import { Field, Input, InputInteiro, Select, Spinner, Switch, useConfirm, useToast } from "../ui/ui";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { InputDecimal } from "../ui/InputDecimal";
import { usePerguntaNoCelular } from "./secoesNoCelular";

// PERM-13/14/15/18: o que a alçada ganhou além do valor: níveis, N de M, prazos, escalada, substitutos, links por e-mail e a política de exportação.
// Tudo nasce desligado e só vale com o módulo em modo ativo (Configurações → Acesso).

export type Fluxo = {
  niveis: { quem: "permissao" | "pessoa" | "grupo" | "supervisor"; id?: string; maximo?: string; necessarios?: number }[];
  expira_min?: number;
  validade_min?: number;
  escalar_apos_min?: number;
  escalar_grupo?: string;
  canal?: "app" | "whatsapp" | "email" | "push" | "";
  exige_stepup_acima?: string;
};

const QUEM = [
  { value: "permissao", label: "Usuários com permissão de aprovação" },
  { value: "pessoa", label: "Uma pessoa" },
  { value: "grupo", label: "Um grupo de acesso" },
  { value: "supervisor", label: "Supervisor da equipe do solicitante" },
];

export function useOpcoesAprovacao(ligado: boolean) {
  return useQuery({ queryKey: ["alcada-opcoes"], enabled: ligado, queryFn: () => api.call(api.client.GET("/config/alcada/opcoes")) });
}

/** Editor do fluxo de uma regra. `salvar(null)` volta ao comportamento de hoje (sem níveis nem prazos). */
export function FluxoEditor({ inicial, aoSalvar, aoFechar }: { inicial: Fluxo | null; aoSalvar: (f: Fluxo | null) => Promise<boolean | void>; aoFechar: () => void }) {
  const opcoes = useOpcoesAprovacao(true);
  const [f, setF] = useState<Fluxo>(inicial ?? { niveis: [{ quem: "permissao" }] });
  const [ocupado, setOcupado] = useState(false);
  const pessoas = (opcoes.data?.pessoas ?? []).map((p) => ({ value: p.id, label: p.nome }));
  const grupos = (opcoes.data?.grupos ?? []).map((g) => ({ value: g.id, label: g.nome }));
  const nivel = (i: number, p: Partial<Fluxo["niveis"][number]>) => setF({ ...f, niveis: f.niveis.map((n, j) => (j === i ? { ...n, ...p } : n)) });
  const enviar = async (valor: Fluxo | null) => {
    setOcupado(true);
    try {
      if ((await aoSalvar(valor)) !== false) aoFechar();
    } finally {
      setOcupado(false);
    }
  };
  const limpo = (): Fluxo => ({
    ...f,
    niveis: f.niveis.map((n) => ({ quem: n.quem, id: n.quem === "pessoa" || n.quem === "grupo" ? n.id : undefined, maximo: n.maximo || undefined, necessarios: n.quem === "pessoa" ? undefined : n.necessarios && n.necessarios > 1 ? n.necessarios : undefined })),
    canal: f.canal === "app" ? "" : f.canal,
    escalar_grupo: f.escalar_apos_min ? f.escalar_grupo : undefined,
    exige_stepup_acima: f.exige_stepup_acima || undefined,
  });
  return (
    <div className="fluxo-editor" data-testid="alcada-fluxo-editor">
      {opcoes.isPending && <Spinner />}
      <ErroApoio consultas={[[opcoes, "as pessoas e os grupos"]]} />
      {f.niveis.map((n, i) => (
        <div className="fluxo-nivel" key={i} data-testid="fluxo-nivel">
          <b>Nível {i + 1}</b>
          <Field label="Aprovador">
            <Select value={n.quem} onChange={(e) => nivel(i, { quem: e.target.value as Fluxo["niveis"][number]["quem"], id: undefined })} options={QUEM} aria-label={`Aprovador do nível ${i + 1}`} />
          </Field>
          {(n.quem === "pessoa" || n.quem === "grupo") && (
            <Field label={n.quem === "pessoa" ? "Pessoa" : "Grupo"}>
              <Select value={n.id ?? ""} onChange={(e) => nivel(i, { id: e.target.value })} options={n.quem === "pessoa" ? pessoas : grupos} placeholder="Selecione" aria-label={`${n.quem === "pessoa" ? "Pessoa" : "Grupo"} do nível ${i + 1}`} />
            </Field>
          )}
          <Field label="Valor máximo (R$)" hint="Vazio = sem teto neste nível">
            <Input inputMode="decimal" value={n.maximo ?? ""} onChange={(e) => nivel(i, { maximo: e.target.value })} aria-label={`Valor máximo do nível ${i + 1}`} />
          </Field>
          {n.quem !== "pessoa" && (
            <Field label="Aprovações necessárias" hint="Pessoas diferentes (N de M)">
              <InputInteiro min={1} max={10} vazio={1} value={n.necessarios ?? 1} onChange={(v) => nivel(i, { necessarios: v ?? 1 })} aria-label={`Aprovações necessárias no nível ${i + 1}`} />
            </Field>
          )}
          {f.niveis.length > 1 && (
            <button type="button" className="btn ghost" onClick={() => setF({ ...f, niveis: f.niveis.filter((_, j) => j !== i) })}>
              Remover nível {i + 1}
            </button>
          )}
        </div>
      ))}
      {f.niveis.length < 5 && (
        <button type="button" className="btn" onClick={() => setF({ ...f, niveis: [...f.niveis, { quem: "permissao" }] })}>
          Adicionar nível
        </button>
      )}
      <div className="fluxo-grade">
        <Field label="Prazo do pedido (min)" hint="Vazio: 4 h na venda, 24 h nos outros">
          <InputInteiro min={5} max={10080} value={f.expira_min} onChange={(v) => setF({ ...f, expira_min: v ?? undefined })} aria-label="Prazo do pedido em minutos" />
        </Field>
        <Field label="Validade da aprovada (min)" hint="Vazio: 24 h">
          <InputInteiro min={5} max={10080} value={f.validade_min} onChange={(v) => setF({ ...f, validade_min: v ?? undefined })} aria-label="Validade da aprovação em minutos" />
        </Field>
        <Field label="Escalar após (min)" hint="Sem decisão neste prazo, o pedido é enviado ao grupo de escalada">
          <InputInteiro min={5} max={2880} value={f.escalar_apos_min} onChange={(v) => setF({ ...f, escalar_apos_min: v ?? undefined })} aria-label="Escalar após minutos" />
        </Field>
        <Field label="Grupo de escalada" hint="Obrigatório com o prazo de escalada">
          <Select value={f.escalar_grupo ?? ""} onChange={(e) => setF({ ...f, escalar_grupo: e.target.value || undefined })} options={grupos} placeholder="Nenhum" aria-label="Grupo de escalada" />
        </Field>
        <Field label="Avisar por" hint={f.canal === "whatsapp" ? "Usa o WhatsApp da empresa e o celular confirmado de quem aprova; sem isso, o link é enviado por e-mail com um aviso" : "Os links só são enviados com «Links de aprovação» ativado, ao aprovador nomeado no nível"}>
          <Select value={f.canal ?? "app"} onChange={(e) => setF({ ...f, canal: e.target.value as Fluxo["canal"] })} options={[{ value: "app", label: "Só no sistema (sino)" }, { value: "email", label: "E-mail" }, { value: "whatsapp", label: "WhatsApp" }, { value: "push", label: "Notificação no aparelho ou e-mail" }]} aria-label="Canal de aviso" />
        </Field>
        <Field label="Código do autenticador acima de (R$)" hint="Vazio = nunca solicita">
          <Input inputMode="decimal" value={f.exige_stepup_acima ?? ""} onChange={(e) => setF({ ...f, exige_stepup_acima: e.target.value })} aria-label="Valor acima do qual se exige o código do autenticador" />
        </Field>
      </div>
      <div className="fech-acoes">
        <button className="btn primary" disabled={ocupado} onClick={() => enviar(limpo())} data-testid="salvar-fluxo">
          Salvar fluxo
        </button>
        {inicial && (
          <button className="btn" disabled={ocupado} onClick={() => enviar(null)}>
            Voltar ao fluxo simples
          </button>
        )}
        <button className="btn ghost" onClick={aoFechar}>
          Cancelar
        </button>
      </div>
    </div>
  );
}

/** Substitutos de quem aprova (férias). O substituto nunca decide o que o titular pediu. */
export function Substitutos({ podeEditar }: { podeEditar: boolean }) {
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const opcoes = useOpcoesAprovacao(true);
  const lista = useQuery({ queryKey: ["alcada-substitutos"], queryFn: () => api.call(api.client.GET("/config/alcada/substitutos")) });
  const [n, setN] = useState({ titular: "", substituto: "", tipo: "venda", inicio: "", fim: "" });
  const [erro, setErro] = useState("");
  const pessoas = (opcoes.data?.pessoas ?? []).map((p) => ({ value: p.id, label: p.nome }));
  const pergunta = usePerguntaNoCelular();
  const salvar = async () => {
    const nome = (id: string) => pessoas.find((p) => p.value === id)?.label ?? "A pessoa";
    if (!(await pergunta.perguntar("Dar poder de aprovação ao substituto?", `${nome(n.substituto)} passa a aprovar no lugar de ${nome(n.titular)}, de ${dataHoraBR(new Date(n.inicio).toISOString())} até ${dataHoraBR(new Date(n.fim).toISOString())}.`, "Cadastrar substituto"))) return;
    setErro("");
    try {
      await api.call(api.client.POST("/config/alcada/substitutos", { body: { titular_id: n.titular, substituto_id: n.substituto, tipo: n.tipo as "venda", inicio: new Date(n.inicio).toISOString(), fim: new Date(n.fim).toISOString() } }));
      setN({ ...n, inicio: "", fim: "" });
      await qc.invalidateQueries({ queryKey: ["alcada-substitutos"] });
      toast("Substituto cadastrado.");
    } catch (e) {
      setErro(msgErro(e, "Não foi possível cadastrar o substituto."));
    }
  };
  const remover = async (id: string) => {
    if (!(await confirm("Remover o substituto?", "Ele deixa de aprovar em substituição ao titular.", "Remover", true))) return;
    try {
      await api.call(api.client.DELETE("/config/alcada/substitutos/{id}", { params: { path: { id } } }));
      await qc.invalidateQueries({ queryKey: ["alcada-substitutos"] });
      toast("Substituto removido.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível remover."), "erro");
    }
  };
  const OK = n.titular && n.substituto && n.inicio && n.fim && n.titular !== n.substituto;
  return (
    <section className="fech-sec" aria-label="Substitutos" data-testid="alcada-substitutos">
      <h3 className="fech-sub">Substitutos de quem aprova</h3>
      <p className="muted fech-intro">Quem aprova pode ser coberto por outra pessoa num período (férias). O substituto aprova o que o titular aprovaria, mas nunca o que o próprio titular solicitou.</p>
      {erro && <div className="fech-erro" role="alert">{erro}</div>}
      <ErroApoio consultas={[[opcoes, "as pessoas"]]} />
      {lista.isPending && <Spinner />}
      {estadoDaLista(lista, false) === "erro" && <ErroCarregar q={lista} oque="os substitutos" />}
      {podeEditar && (
        <div className="fech-card">
          <div className="fech-acoes">
            <Field label="Titular"><Select value={n.titular} onChange={(e) => setN({ ...n, titular: e.target.value })} options={pessoas} placeholder="Selecione" aria-label="Titular" /></Field>
            <Field label="Substituto"><Select value={n.substituto} onChange={(e) => setN({ ...n, substituto: e.target.value })} options={pessoas} placeholder="Selecione" aria-label="Substituto" /></Field>
            <Field label="Vale para"><Select value={n.tipo} onChange={(e) => setN({ ...n, tipo: e.target.value })} options={[{ value: "venda", label: "Venda" }, { value: "compra", label: "Compra" }, { value: "pagamento", label: "Pagamento" }, { value: "exportacao", label: "Exportação" }]} aria-label="Tipo" /></Field>
            <Field label="De"><Input type="datetime-local" value={n.inicio} onChange={(e) => setN({ ...n, inicio: e.target.value })} aria-label="Início" /></Field>
            <Field label="Até"><Input type="datetime-local" value={n.fim} onChange={(e) => setN({ ...n, fim: e.target.value })} aria-label="Fim" /></Field>
            <button className="btn primary" disabled={!OK} onClick={salvar} data-testid="salvar-substituto">Cadastrar</button>
          </div>
        </div>
      )}
      {lista.data?.length === 0 && <p className="muted">Nenhum substituto cadastrado.</p>}
      <ul className="fech-lista">
        {(lista.data ?? []).map((s) => (
          <li key={s.id} className="fech-exc" data-testid="substituto">
            <div>
              <b>{s.substituto_nome} no lugar de {s.titular_nome}</b>
              <small>{s.tipo} · {dataHoraBR(s.inicio)} a {dataHoraBR(s.fim)}</small>
            </div>
            {podeEditar && <button className="btn ghost" onClick={() => remover(s.id)}>Remover</button>}
          </li>
        ))}
      </ul>
      {node}
      {pergunta.node}
    </section>
  );
}

/** Interruptores da empresa: links por e-mail (desligados) e a política de exportação. */
export function OpcoesAprovacao() {
  const toast = useToast();
  const qc = useQueryClient();
  const q = useOpcoesAprovacao(true);
  const [ed, setEd] = useState<{ motivo: number | null; aprovar: number | null; marca: boolean } | null>(null);
  const [lote, setLote] = useState<number | null | undefined>(undefined); // undefined = sem mudança
  const pergunta = usePerguntaNoCelular();
  if (q.isPending) return <Spinner />;
  if (!q.data) return <ErroCarregar q={q} oque="as opções" />;
  const o = q.data;
  const atual = ed ?? { motivo: o.exportacao.motivo_acima ?? null, aprovar: o.exportacao.aprovar_acima ?? null, marca: o.exportacao.marca };
  const loteSalvo = o.lote_abaixo_de ? Number(o.lote_abaixo_de) : null;
  const gravar = async (links: boolean, quem: string, e = atual, valorLote = loteSalvo) => {
    if (!(await pergunta.perguntar("Alterar as opções de aprovação?", quem, "Alterar opções"))) return;
    try {
      await api.call(api.client.PUT("/config/alcada/opcoes", { body: { links_por_mensagem: links, exportacao: { motivo_acima: e.motivo, aprovar_acima: e.aprovar, marca: e.marca }, lote_abaixo_de: valorLote === null ? "" : valorLote.toFixed(2) } }));
      setEd(null);
      setLote(undefined);
      await qc.invalidateQueries({ queryKey: ["alcada-opcoes"] });
      toast("Opções salvas.");
    } catch (er) {
      toast(msgErro(er, "Não foi possível salvar."), "erro");
    }
  };
  return (
    <section className="fech-sec" aria-label="Links e exportação" data-testid="alcada-opcoes">
      {pergunta.node}
      <h3 className="fech-sub">Links de aprovação e exportação</h3>
      <div className="fech-card">
        <div>
          <b>Links de aprovação</b>
          <small>Envia a cada aprovador habilitado um link de uso único (15 minutos) que só abre na conta dele. Desativado por padrão.</small>
        </div>
        <Switch checked={o.links_por_mensagem} onChange={(v) => gravar(v, v ? "Quem aprova na empresa passa a receber links de aprovação por mensagem." : "Quem aprova na empresa deixa de receber links de aprovação por mensagem.")} label="Links de aprovação por mensagem" />
      </div>
      <div className="fech-card">
        <div>
          <b>Exportação de listas e relatórios</b>
          <small>Acima do número de linhas, exige o motivo ou a aprovação de outra pessoa; a aprovação é válida para aquele conteúdo, uma única vez. A tela de um relatório também respeita esse limite. Aplica-se com o módulo em modo ativo. Não impede foto da tela nem copiar e colar: dificulta a extração em volume e deixa registro.</small>
        </div>
        <div className="fech-acoes">
          <Field label="Exigir motivo acima de (linhas)"><InputInteiro min={0} value={atual.motivo} onChange={(v) => setEd({ ...atual, motivo: v })} aria-label="Exigir motivo acima de linhas" /></Field>
          <Field label="Exigir aprovação acima de (linhas)"><InputInteiro min={0} value={atual.aprovar} onChange={(v) => setEd({ ...atual, aprovar: v })} aria-label="Exigir aprovação acima de linhas" /></Field>
          <Field label="Marca de origem no arquivo"><Switch checked={atual.marca} onChange={(v) => setEd({ ...atual, marca: v })} label="Marca de origem no arquivo" /></Field>
          <button className="btn primary" onClick={() => gravar(o.links_por_mensagem, "A regra vale para todas as pessoas da empresa que exportam listas e relatórios.")} disabled={!ed} data-testid="salvar-exportacao">Salvar</button>
        </div>
      </div>
      <div className="fech-card">
        <div>
          <b>Aprovação em lote</b>
          <small>Aprovação de vários pedidos de compra, pagamento e venda de uma só vez, apenas com valor por item abaixo deste e com confirmação digitada; cada um é registrado individualmente. Vazio = sem lote. Liberação de limite do vendedor, exportação e pedidos de agente continuam individuais.</small>
        </div>
        <div className="fech-acoes">
          <Field label="Valor por item abaixo de (R$)"><InputDecimal value={lote === undefined ? loteSalvo : lote} onChange={setLote} aria-label="Valor por item para aprovar em lote" /></Field>
          <button className="btn primary" onClick={() => gravar(o.links_por_mensagem, "A regra vale para todos que aprovam pedidos na empresa.", { motivo: o.exportacao.motivo_acima ?? null, aprovar: o.exportacao.aprovar_acima ?? null, marca: o.exportacao.marca }, lote === undefined ? loteSalvo : lote)} disabled={lote === undefined} data-testid="salvar-lote">Salvar</button>
        </div>
      </div>
    </section>
  );
}
