import { CalendarBlank, CalendarCheck, CaretLeft, CaretRight, Check, Funnel, GoogleLogo, Lock, MicrosoftOutlookLogo, Plus } from "@phosphor-icons/react";
import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";
import { useAgora } from "../../lib/agora";
import { ehNaoEncontrado, msgErroComPasso, msgErroSimples } from "../../lib/erro";
import { api, useCan, useMe } from "../../lib/session";
import { dataCurta } from "../../lib/datas";
import { useModoUI } from "../../shell/modo-ui";
import { aoLadoDoPonteiro, emCss } from "../../lib/tamanho-tela";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { Empty, Sheet, Spinner, useToast } from "../../ui/ui";
import {
  addMeses, ALTURA_DIA, CAMADAS, camadaDe, chaveItem, diaLongo, diasDe, diaSemana, DOW, HORA_PX, hojeISO, horaDe, iconeDoItem, inicioMes, inicioSemana, instante,
  diasDaLista, instanteMin, intervaloDaVisao, minutosDoDia, nomeMes, passo, quandoTexto, tituloDaVisao, type Camada, type Item, type Prefs, type VisaoTipo,
} from "./comum";
import { AnotarRapido } from "./AnotarRapido";
import { AssinarCalendario } from "./AssinarCalendario";
import { GoogleAgenda } from "./GoogleAgenda";
import { DetalheItem, FormularioItem, useRecarregarAgenda, type Rascunho } from "./Formulario";
import "./agenda.css";

const VISOES: { v: VisaoTipo; r: string }[] = [
  { v: "dia", r: "Dia" },
  { v: "semana", r: "Semana" },
  { v: "mes", r: "Mês" },
  { v: "lista", r: "Lista" },
];

type Alvo = { dia: string; min?: number };

// ---------- Arrastar para reagendar (mouse; no toque o reagendamento é pelo «Editar») ----------

function useArrastar(aoSoltar: (it: Item, alvo: Alvo) => void) {
  const [alvoDia, setAlvoDia] = useState<string | null>(null);
  const [dica, setDica] = useState<{ x: number; y: number; texto: string } | null>(null);
  const suprime = useRef(false);
  const aoSoltarRef = useRef(aoSoltar);
  aoSoltarRef.current = aoSoltar;

  const iniciar = (it: Item, comHora: boolean) => (e: React.PointerEvent<HTMLElement>) => {
    if (e.pointerType !== "mouse" || e.button !== 0 || it.somente_leitura || it.camada !== "meus") return;
    const el = e.currentTarget;
    const r0 = el.getBoundingClientRect();
    const sx = e.clientX, sy = e.clientY, offY = e.clientY - r0.top;
    let moveu = false;
    let alvo: Alvo | null = null;
    el.setPointerCapture(e.pointerId);
    const mover = (ev: PointerEvent) => {
      const dx = ev.clientX - sx, dy = ev.clientY - sy;
      if (!moveu && Math.hypot(dx, dy) < 5) return;
      moveu = true;
      el.classList.add("arrastando");
      el.style.transform = `translate(${emCss(dx)}px, ${emCss(dy)}px)`; // A-01: ponteiro e retângulos vêm em px da tela
      el.style.pointerEvents = "none";
      const sob = document.elementFromPoint(ev.clientX, ev.clientY)?.closest<HTMLElement>("[data-dia]") ?? null;
      el.style.pointerEvents = "";
      alvo = null;
      let texto = "";
      if (sob) {
        const dia = sob.dataset.dia!;
        if (sob.dataset.grade && comHora) {
          const rc = sob.getBoundingClientRect();
          const min = Math.max(0, Math.min(24 * 60 - 15, Math.round(((emCss(ev.clientY - offY - rc.top) / HORA_PX) * 60) / 15) * 15));
          alvo = { dia, min };
          texto = `${dataCurta(dia)} às ${String(Math.floor(min / 60)).padStart(2, "0")}:${String(min % 60).padStart(2, "0")}`;
        } else {
          alvo = { dia };
          texto = dataCurta(dia);
        }
      }
      setAlvoDia(alvo?.dia ?? null);
      setDica(alvo ? { ...aoLadoDoPonteiro(ev.clientX, ev.clientY, 150, 26), texto } : null);
    };
    const soltar = () => {
      el.removeEventListener("pointermove", mover);
      el.removeEventListener("pointerup", soltar);
      el.removeEventListener("pointercancel", soltar);
      el.classList.remove("arrastando");
      el.style.transform = "";
      setAlvoDia(null);
      setDica(null);
      if (moveu) {
        suprime.current = true;
        setTimeout(() => (suprime.current = false), 0);
        if (alvo) aoSoltarRef.current(it, alvo);
      }
    };
    el.addEventListener("pointermove", mover);
    el.addEventListener("pointerup", soltar);
    el.addEventListener("pointercancel", soltar);
  };
  return { iniciar, alvoDia, dica, suprime };
}

// ---------- Peças ----------

function Chip({ it, onAbrir, drag, grade }: { it: Item; onAbrir: (it: Item) => void; drag?: ReturnType<typeof useArrastar>; grade?: boolean }) {
  const cam = camadaDe(it.camada);
  const Ic = iconeDoItem(it);
  const proprio = it.camada === "meus" && !it.somente_leitura;
  const hora = !it.dia_todo && it.camada === "meus" ? horaDe(it.inicio) : "";
  return (
    <button
      type="button"
      className={`ag-ev ${it.camada === "meus" ? "own" : ""} ${proprio ? "arrastavel" : ""} ${it.concluido ? "done" : ""} ${it.atrasado ? "late" : ""} ${it.ocupado ? "ocupado" : ""}`}
      style={{ ["--lc" as string]: cam.cor }}
      onPointerDown={proprio && drag ? drag.iniciar(it, !it.dia_todo) : undefined}
      onClick={() => { if (drag?.suprime.current) return; onAbrir(it); }}
      aria-label={`${cam.nome}: ${it.titulo}`}
      data-testid="agenda-item"
      data-camada={it.camada}
      data-tipo={it.tipo}
    >
      {grade ? (
        <>
          <span className="row1"><Ic weight="fill" /><span className="et">{it.titulo}</span></span>
          {hora && <span className="tm">{hora}{it.fim ? ` – ${horaDe(it.fim)}` : ""}</span>}
        </>
      ) : (
        <>
          <Ic weight="fill" />
          <span className="et">{hora && <b style={{ fontWeight: 600 }}>{hora} </b>}{it.titulo}</span>
        </>
      )}
    </button>
  );
}

/** Distribui os itens com hora de um dia em colunas, para os que se sobrepõem ficarem lado a lado. */
function posicionar(itens: Item[]) {
  const ev = itens
    .map((it) => {
      const ini = minutosDoDia(it.inicio);
      const fim = it.fim ? Math.max(ini + 25, Math.min(24 * 60, minutosDoDia(it.fim) || 24 * 60)) : ini + 30;
      return { it, ini, fim, col: 0, n: 1 };
    })
    .sort((a, b) => a.ini - b.ini || b.fim - a.fim);
  let grupo: typeof ev = [];
  let fimGrupo = -1;
  const fecha = () => {
    const n = Math.max(1, ...grupo.map((e) => e.col + 1));
    grupo.forEach((e) => (e.n = n));
    grupo = [];
  };
  for (const e of ev) {
    if (grupo.length && e.ini >= fimGrupo) fecha();
    const usadas = grupo.filter((g) => g.fim > e.ini).map((g) => g.col);
    while (usadas.includes(e.col)) e.col++;
    grupo.push(e);
    fimGrupo = Math.max(fimGrupo, e.fim);
  }
  fecha();
  return ev;
}

function Grade({ dias, itens, hoje, onAbrir, onNovo, drag }: { dias: string[]; itens: Item[]; hoje: string; onAbrir: (it: Item) => void; onNovo: (dia: string, min: number) => void; drag: ReturnType<typeof useArrastar> }) {
  const agoraMs = useAgora(60000);
  const agora = useMemo(() => new Date(agoraMs), [agoraMs]);
  const porDia = (d: string) => itens.filter((i) => i.dia === d);
  const maxTodo = 3;
  const minAgora = minutosDoDia(agora.toISOString());
  return (
    <div className="ag-cal" data-testid="agenda-grade" style={{ ["--n" as string]: dias.length }}>
      <div className="ag-head">
        <div />
        {dias.map((d) => (
          <div key={d} className={d === hoje ? "today" : ""}>{DOW[diaSemana(d)]}<b>{Number(d.slice(8))}</b></div>
        ))}
      </div>
      <div className="ag-all">
        <div>dia todo</div>
        {dias.map((d) => {
          const todos = porDia(d).filter((i) => i.dia_todo || i.camada !== "meus");
          return (
            <div key={d} data-dia={d} className={drag.alvoDia === d ? "drop" : ""}>
              {todos.slice(0, maxTodo).map((i) => <Chip key={chaveItem(i)} it={i} onAbrir={onAbrir} drag={drag} />)}
              {todos.length > maxTodo && <button type="button" className="ag-more" onClick={() => onAbrir(todos[maxTodo]!)}>+{todos.length - maxTodo} mais</button>}
            </div>
          );
        })}
      </div>
      <div className="ag-body">
        <div className="ag-hrs">{Array.from({ length: 24 }, (_, h) => <span key={h}>{String(h).padStart(2, "0")}:00</span>)}</div>
        {dias.map((d) => (
          <div key={d} className={`ag-col ${d === hoje ? "today" : ""} ${drag.alvoDia === d ? "drop" : ""}`} data-dia={d} data-grade="1" style={{ height: ALTURA_DIA }}>
            {Array.from({ length: 24 }, (_, h) => (
              // A11Y-04: a hora vazia não é controle (o teclado cria pelo botão «Novo»); fica fora da árvore de acessibilidade.
              <div key={h} className="hr" aria-hidden data-sem-teclado="o teclado cria compromisso pelo botão Novo" onClick={(e) => { if (e.target === e.currentTarget) onNovo(d, h * 60); }} />
            ))}
            {posicionar(porDia(d).filter((i) => !i.dia_todo && i.camada === "meus")).map(({ it, ini, fim, col, n }) => (
              <div key={chaveItem(it)} style={{ display: "contents" }}>
                <ChipGrade it={it} onAbrir={onAbrir} drag={drag} pos={{ x: col / n, w: 1 / n, t: (ini / 60) * HORA_PX, h: Math.max(22, ((fim - ini) / 60) * HORA_PX - 2) }} />
              </div>
            ))}
            {d === hoje && <div className="ag-now" style={{ top: (minAgora / 60) * HORA_PX }} aria-hidden />}
          </div>
        ))}
      </div>
    </div>
  );
}

function ChipGrade({ it, onAbrir, drag, pos }: { it: Item; onAbrir: (it: Item) => void; drag: ReturnType<typeof useArrastar>; pos: { x: number; w: number; t: number; h: number } }) {
  const cam = camadaDe(it.camada);
  const Ic = iconeDoItem(it);
  const proprio = !it.somente_leitura;
  return (
    <button
      type="button"
      className={`ag-ev own ${proprio ? "arrastavel" : ""} ${it.concluido ? "done" : ""} ${it.atrasado ? "late" : ""} ${it.ocupado ? "ocupado" : ""}`}
      style={{ ["--lc" as string]: cam.cor, ["--x" as string]: pos.x, ["--w" as string]: pos.w, ["--t" as string]: `${pos.t}px`, ["--h" as string]: `${pos.h}px` }}
      onPointerDown={proprio ? drag.iniciar(it, true) : undefined}
      onClick={() => { if (drag.suprime.current) return; onAbrir(it); }}
      aria-label={`${cam.nome}: ${it.titulo}`}
      data-testid="agenda-item"
      data-camada={it.camada}
      data-tipo={it.tipo}
    >
      <span className="row1"><Ic weight="fill" /><span className="et">{it.titulo}</span></span>
      <span className="tm">{horaDe(it.inicio)}{it.fim ? ` – ${horaDe(it.fim)}` : ""}</span>
    </button>
  );
}

function Mes({ ref0, itens, hoje, selecionado, onSelecionar, onAbrir, drag }: { ref0: string; itens: Item[]; hoje: string; selecionado: string; onSelecionar: (d: string) => void; onAbrir: (it: Item) => void; drag: ReturnType<typeof useArrastar> }) {
  const inicio = inicioSemana(inicioMes(ref0));
  const dias = diasDe(inicio, 42);
  const max = 3;
  return (
    <div className="ag-cal" data-testid="agenda-mes">
      <div className="ag-mg">
        {DOW.map((d) => <div key={d} className="dow">{d}</div>)}
        {dias.map((d) => {
          const l = itens.filter((i) => i.dia === d);
          return (
            <div key={d} data-dia={d} className={`ag-mc ${d.slice(0, 7) !== ref0.slice(0, 7) ? "out" : ""} ${d === hoje ? "today" : ""} ${d === selecionado ? "sel" : ""} ${drag.alvoDia === d ? "drop" : ""}`}>
              <button type="button" className="dn" onClick={() => onSelecionar(d)} aria-label={diaLongo(d)}>{Number(d.slice(8))}</button>
              {l.slice(0, max).map((i) => <Chip key={chaveItem(i)} it={i} onAbrir={onAbrir} drag={drag} />)}
              {l.length > max && <button type="button" className="ag-more" onClick={() => onSelecionar(d)}>+{l.length - max} mais</button>}
              <div className="ag-dots">{l.slice(0, 4).map((i) => <i key={chaveItem(i)} style={{ ["--lc" as string]: camadaDe(i.camada).cor }} />)}</div>
            </div>
          );
        })}
      </div>
    </div>
  );
}

function Linha({ it, onAbrir, onConcluir }: { it: Item; onAbrir: (it: Item) => void; onConcluir?: (it: Item) => void }) {
  const cam = camadaDe(it.camada);
  const Ic = iconeDoItem(it);
  const marca = it.camada === "meus" && (!it.somente_leitura || it.pode_concluir) && it.tipo === "tarefa" && !it.concluido && onConcluir;
  return (
    <div style={{ display: "flex", alignItems: "center", borderBottom: "1px solid var(--border)", paddingLeft: marca ? 12 : 0 }}>
      {marca && <button type="button" className="ag-cb" role="checkbox" aria-checked={false} aria-label="Concluir tarefa" onClick={() => onConcluir!(it)} data-testid="agenda-marcar"><Check weight="bold" /></button>}
      <button type="button" className={`ag-lrow ${it.concluido ? "done" : ""}`} style={{ ["--lc" as string]: cam.cor, borderBottom: 0 }} onClick={() => onAbrir(it)} data-testid="agenda-item" data-camada={it.camada}>
        <span className="tm">{it.camada === "meus" && !it.dia_todo ? horaDe(it.inicio) : "dia todo"}</span>
        <span className="bar" />
        <span className="mid">
          <b><Ic weight="fill" /><span>{it.titulo}</span></b>
          <small>{[it.camada === "meus" ? undefined : cam.nome, it.pessoa_nome, it.subtitulo || (it.camada === "meus" ? it.local : ""), it.camada === "meus" && it.fim && !it.dia_todo ? quandoTexto(it) : "", it.meu_papel ? `${it.meu_papel === "atribuido" ? "Atribuída por" : "Convite de"} ${it.dono_nome}` : ""].filter(Boolean).join(" · ")}</small>
        </span>
        <span className="rt">
          {it.atrasado && <span className="status s-cancel">Atrasado</span>}
          {it.minha_resposta === "pendente" && <span className="status s-wait ag-pend" data-testid="agenda-pendente">Aceitar?</span>}
          {it.concluido && <span className="status s-ok">Concluído</span>}
        </span>
      </button>
    </div>
  );
}

function Lista({ dias, itens, onAbrir, onConcluir, vazio }: { dias: string[]; itens: Item[]; onAbrir: (it: Item) => void; onConcluir: (it: Item) => void; vazio: React.ReactNode }) {
  const hoje = hojeISO();
  const com = dias.filter((d) => itens.some((i) => i.dia === d));
  if (!com.length) return <div className="ag-cal">{vazio}</div>;
  return (
    <div className="ag-cal" data-testid="agenda-lista">
      {com.map((d) => (
        <section key={d}>
          <div className="ag-lday">{diaLongo(d)}{d === hoje && <small>hoje</small>}</div>
          {itens.filter((i) => i.dia === d).map((i) => <Linha key={chaveItem(i)} it={i} onAbrir={onAbrir} onConcluir={onConcluir} />)}
        </section>
      ))}
    </div>
  );
}

function MiniCalendario({ ref0, selecionado, onEscolher, onMes }: { ref0: string; selecionado: string; onEscolher: (d: string) => void; onMes: (n: number) => void }) {
  const hoje = hojeISO();
  const dias = diasDe(inicioSemana(inicioMes(ref0)), 42);
  return (
    <div>
      <div className="ag-mc-head">
        <button type="button" className="ag-icon" onClick={() => onMes(-1)} aria-label="Mês anterior"><CaretLeft className="ic" /></button>
        <span>{nomeMes(ref0)}</span>
        <button type="button" className="ag-icon" onClick={() => onMes(1)} aria-label="Próximo mês"><CaretRight className="ic" /></button>
      </div>
      <div className="ag-mini">
        {DOW.map((d) => <div key={d} className="h">{d[0]!.toUpperCase()}</div>)}
        {dias.map((d) => (
          <button type="button" key={d} className={`${d.slice(0, 7) !== ref0.slice(0, 7) ? "out" : ""} ${d === hoje ? "today" : ""} ${d === selecionado ? "sel" : ""}`} onClick={() => onEscolher(d)} aria-label={diaLongo(d)}>{Number(d.slice(8))}</button>
        ))}
      </div>
    </div>
  );
}

function Lateral({ ref0, onEscolher, camadas, ocultas, onAlternar, pessoas, pessoasSel, onPessoa, onMes }: {
  ref0: string; onEscolher: (d: string) => void; camadas: Camada[]; ocultas: string[]; onAlternar: (c: string) => void;
  pessoas?: { id: string; nome: string }[]; pessoasSel: string[]; onPessoa: (id: string) => void; onMes: (n: number) => void;
}) {
  return (
    <aside className="ag-side" aria-label="Calendário e camadas" data-testid="agenda-lateral">
      <MiniCalendario ref0={ref0} selecionado={ref0} onEscolher={onEscolher} onMes={onMes} />
      <div>
        <h4>Camadas</h4>
        {CAMADAS.filter((c) => (c.chave !== "google" && c.chave !== "outlook") || ocultas.includes(c.chave) || camadas.some((x) => x.chave === c.chave)).map((c) => {
          const est = camadas.find((x) => x.chave === c.chave);
          const trancada = est?.estado === "trancada";
          const ligada = !ocultas.includes(c.chave) && !trancada;
          const Ic = c.icone;
          return (
            <label key={c.chave} className={`ag-lyr ${trancada ? "lock" : ""}`} style={{ ["--lc" as string]: c.cor }} title={trancada ? "Seu grupo de acesso não tem a permissão desta camada" : c.dica}>
              <input type="checkbox" checked={ligada} disabled={trancada} onChange={() => onAlternar(c.chave)} data-testid={`agenda-camada-${c.chave}`} aria-label={c.nome} />
              <span className="sq"><i /></span>
              <span className="ln">{trancada ? <Lock className="ic" /> : <Ic className="ic" />}{c.nome}</span>
              {est?.estado === "indisponivel" ? <span className="ag-aviso-camada">indisponível</span> : <span className="n">{trancada || !ligada ? "" : est?.quantidade ?? ""}</span>}
            </label>
          );
        })}
      </div>
      {pessoas && (
        <div>
          <h4>Pessoas</h4>
          {pessoas.map((p) => (
            <label key={p.id} className="ag-lyr" style={{ ["--lc" as string]: "var(--accent)" }}>
              <input type="checkbox" checked={pessoasSel.includes(p.id)} onChange={() => onPessoa(p.id)} />
              <span className="sq"><i /></span>
              <span className="ln">{p.nome}</span>
            </label>
          ))}
          <p className="muted" style={{ fontSize: 11.5, margin: "6px 6px 0" }}>Sem seleção, é exibida toda a equipe.</p>
        </div>
      )}
    </aside>
  );
}

// ---------- Página ----------

/** Agenda: «Minha agenda» e «Agenda da equipe». */
export function Agenda({ equipe = false }: { equipe?: boolean }) {
  const can = useCan();
  const modo = useModoUI();
  const toast = useToast();
  const recarregar = useRecarregarAgenda();
  const hoje = hojeISO();
  const prefs = useQuery({ queryKey: ["agenda", "prefs"], queryFn: () => api.call(api.client.GET("/agenda/preferencias")), staleTime: 60_000 });
  const [visao, setVisao] = useState<VisaoTipo | null>(null);
  const v: VisaoTipo = visao ?? (modo === "celular" ? "dia" : ((prefs.data?.visao_padrao as VisaoTipo) ?? "semana"));
  const [ref0, setRef] = useState(hoje);
  const [ocultas, setOcultas] = useState<string[] | null>(null);
  const pendentes = useRef<string[] | null>(null); // camadas escolhidas antes de as preferências chegarem
  const ocultasAtuais = ocultas ?? prefs.data?.camadas_ocultas ?? [];
  const [pessoasSel, setPessoasSel] = useState<string[]>([]);
  const [lojaSel, setLojaSel] = useState("");
  const me = useMe().data;
  const [detalheId, setDetalheId] = useState<string | null>(() => new URLSearchParams(window.location.search).get("item"));
  const [detalhe, setDetalhe] = useState<Item | null>(null);
  const [form, setForm] = useState<{ item: Item | null; rascunho?: Rascunho } | null>(null);
  const [filtros, setFiltros] = useState(false);
  const [assinar, setAssinar] = useState(false);
  const [google, setGoogle] = useState<"google" | "microsoft" | null>(null);
  const [verMais, setVerMais] = useState(0);
  const [selecionado, setSelecionado] = useState(hoje);

  const base = intervaloDaVisao(v, ref0, verMais);
  const camadasPedidas = CAMADAS.map((c) => c.chave).filter((c) => !ocultasAtuais.includes(c)).join(",");
  const escopo = equipe ? "equipe" : "minhas";
  const dados = useQuery({
    queryKey: ["agenda", "visao", base.de, base.ate, escopo, camadasPedidas, pessoasSel.join(","), lojaSel],
    queryFn: () => api.call(api.client.GET("/agenda", { params: { query: { de: base.de, ate: base.ate, escopo, camadas: camadasPedidas || "meus", pessoas: pessoasSel.join(",") || undefined, loja_id: lojaSel || undefined } } })),
    placeholderData: keepPreviousData,
    refetchInterval: 60_000,
  });
  const pessoas = useQuery({ queryKey: ["agenda", "pessoas"], enabled: equipe && can("agenda.equipe.ver"), queryFn: () => api.call(api.client.GET("/agenda/pessoas")) });

  // CON-08/CRM-G14: volta da autorização do Google ou do Outlook (?conexao=ok|erro&mensagem=…&app=google_agenda|outlook_agenda): avisa, abre o painel do provedor e limpa o endereço
  useEffect(() => {
    const q = new URLSearchParams(window.location.search);
    const r = q.get("conexao");
    const app = q.get("app");
    if (!r || (app !== "google_agenda" && app !== "outlook_agenda")) return;
    toast(q.get("mensagem") || (r === "ok" ? "Conta conectada." : "Não foi possível conectar."), r === "ok" ? "ok" : "erro");
    setGoogle(app === "outlook_agenda" ? "microsoft" : "google");
    window.history.replaceState(null, "", window.location.pathname);
  }, []); // eslint-disable-line react-hooks/exhaustive-deps -- lê o retorno da conexão uma vez, na montagem

  // O link do sino abre o item: /agenda?item=ID
  useEffect(() => {
    if (!detalheId) return;
    // O aviso de uma série repetida traz também a ocorrência (?item=ID&ocorrencia=AAAA-MM-DD): abre a ocorrência, não a série.
    const oc = new URLSearchParams(window.location.search).get("ocorrencia");
    api.call(api.client.GET("/agenda/itens/{id}", { params: { path: { id: detalheId } } }))
      .then(async (it) => {
        if (oc && it.repetir) {
          const v = await api.call(api.client.GET("/agenda", { params: { query: { de: oc, ate: oc, camadas: "meus" } } })).catch((e) => { toast(msgErroComPasso(e, "Não foi possível abrir a ocorrência deste dia.", "Exibindo a série completa."), "erro"); return null; });
          it = v?.itens.find((x) => x.id === it.id && x.ocorrencia === oc) ?? it;
        }
        setDetalhe(it);
        setRef(it.dia);
      })
      // QUAL-40: só o 404 é «não encontrado»; rede ou 500 dizem que não foi possível abrir
      .catch((e) => toast(ehNaoEncontrado(e) ? "Item não encontrado." : msgErroSimples(e, "Não foi possível abrir o item."), "erro"))
      .finally(() => { setDetalheId(null); if (window.location.search) window.history.replaceState(null, "", window.location.pathname); });
  }, [detalheId]); // eslint-disable-line react-hooks/exhaustive-deps -- só quando chega um id novo pelo aviso

  const salvaPrefs = useMutation({
    mutationFn: (camadas_ocultas: string[]) => api.call(api.client.PUT("/agenda/preferencias", { body: { camadas_ocultas, visao_padrao: (prefs.data?.visao_padrao ?? "semana") as Prefs["visao_padrao"], lembrete_min: prefs.data?.lembrete_min ?? null, lembrete_email: prefs.data?.lembrete_email ?? false, resumo_email: prefs.data?.resumo_email ?? false, resumo_hora: prefs.data?.resumo_hora ?? undefined } })),
  });
  const alternar = (c: string) => {
    const novas = ocultasAtuais.includes(c) ? ocultasAtuais.filter((x) => x !== c) : [...ocultasAtuais, c];
    setOcultas(novas);
    // UX-44: sem ter lido as preferências, gravar mandaria o padrão por cima do que a pessoa tinha salvo.
    // A escolha feita antes de elas chegarem não se perde: fica guardada e é gravada quando chegam (efeito abaixo).
    if (equipe) return;
    if (prefs.data) salvaPrefs.mutate(novas.filter((x) => x !== "meus"));
    else pendentes.current = novas;
  };
  useEffect(() => {
    if (!prefs.data || !pendentes.current) return;
    salvaPrefs.mutate(pendentes.current.filter((x) => x !== "meus"));
    pendentes.current = null;
  }, [prefs.data]); // eslint-disable-line react-hooks/exhaustive-deps -- só quando as preferências chegam

  const itens = dados.data?.itens ?? [];
  const camadas = dados.data?.camadas ?? [];

  const reagenda = useMutation({
    mutationFn: ({ it, inicio }: { it: Item; inicio: string }) => api.call(api.client.PATCH("/agenda/itens/{id}", { params: { path: { id: it.id } }, body: { inicio, ...(it.repetir ? { escopo: "so_esta" as const, ocorrencia: it.ocorrencia } : {}) } })),
    onSuccess: (novo, { it }) => {
      recarregar();
      toast(`Reagendado para ${dataCurta(novo.dia)}${novo.dia_todo ? "" : " às " + horaDe(novo.inicio)}`, "ok", {
        rotulo: "Desfazer",
        aoTocar: () =>
          api.call(api.client.PATCH("/agenda/itens/{id}", { params: { path: { id: it.id } }, body: { inicio: it.inicio, fim: it.fim ?? undefined, ...(it.repetir ? { escopo: "so_esta" as const, ocorrencia: it.ocorrencia } : { sem_fim: !it.fim }) } })).then(recarregar).catch((e: Error) => toast(e.message, "erro")),
      });
    },
    onError: (e: Error) => toast(e.message || "Não foi possível reagendar.", "erro"),
  });
  const arrastar = useArrastar((it, alvo) => {
    const inicio = it.dia_todo ? instante(alvo.dia, "00:00") : instanteMin(alvo.dia, alvo.min ?? minutosDoDia(it.inicio));
    if (new Date(inicio).getTime() === new Date(it.inicio).getTime() || (alvo.dia === it.dia && alvo.min === undefined)) return;
    reagenda.mutate({ it, inicio });
  });
  const concluirRapido = useMutation({
    mutationFn: (it: Item) => api.call(api.client.POST("/agenda/itens/{id}/concluir", { params: { path: { id: it.id } }, body: { ocorrencia: it.ocorrencia || undefined } })),
    onSuccess: () => { recarregar(); toast("Tarefa concluída"); },
    onError: (e: Error) => toast(e.message || "Não foi possível concluir.", "erro"),
  });

  const novo = (rascunho?: Rascunho) => setForm({ item: null, rascunho });
  const dias = v === "dia" ? [ref0] : diasDe(inicioSemana(ref0), 7);
  const compacto = modo === "celular";
  const itensDoDia = (d: string) => itens.filter((i) => i.dia === d);

  const vazio = (
    <div className="ag-vazio" data-testid="agenda-vazio">
      <CalendarBlank size={32} />
      <h3>Nenhum registro</h3>
      <p>{equipe ? "Nenhuma pessoa tem itens neste período." : "Nenhum item neste período. Crie um compromisso, uma tarefa ou um retorno."}</p>
      {can("agenda.editar") && <button className="btn primary" onClick={() => novo({ dia: ref0 })}><Plus className="ic" />Novo item</button>}
    </div>
  );

  const lateral = (
    <Lateral ref0={ref0} onEscolher={(d) => { setRef(d); setSelecionado(d); setFiltros(false); }} camadas={camadas} ocultas={ocultasAtuais} onAlternar={alternar}
      pessoas={equipe ? pessoas.data : undefined} pessoasSel={pessoasSel} onPessoa={(id) => setPessoasSel((s) => (s.includes(id) ? s.filter((x) => x !== id) : [...s, id]))} onMes={(n) => setRef(addMeses(ref0, n))} />
  );

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Agenda</div>
          <h1>{equipe ? "Agenda da equipe" : "Minha agenda"}</h1>
        </div>
        <div className="actions">
          {!equipe && <button className="btn" onClick={() => setAssinar(true)} data-testid="agenda-assinar"><CalendarCheck className="ic" />Assinar no meu calendário</button>}
          {!equipe && <button className="btn" onClick={() => setGoogle("google")} data-testid="agenda-google-abrir"><GoogleLogo className="ic" />Google Agenda</button>}
          {!equipe && <button className="btn" onClick={() => setGoogle("microsoft")} data-testid="agenda-outlook-abrir"><MicrosoftOutlookLogo className="ic" />Outlook</button>}
          {can("agenda.editar") && !equipe && <button className="btn primary ag-novo-desk" onClick={() => novo({ dia: v === "mes" ? selecionado : ref0 })} data-testid="agenda-novo"><Plus className="ic" />Novo item</button>}
        </div>
      </div>
      {can("agenda.editar") && !equipe && <AnotarRapido aoRascunho={novo} />}
      {/* UX-44: a agenda abre com a visão e as camadas padrão; avisa que as preferências e a lista de pessoas não foram lidas */}
      <ErroOpcoes q={prefs} oque="as preferências da agenda" />
      {equipe && <ErroOpcoes q={pessoas} oque="a lista de pessoas" />}
      <div className="ag">
        {modo === "desktop" && lateral}
        <div style={{ minWidth: 0 }}>
          <div className="ag-tool">
            <button className="btn" onClick={() => { setRef(hoje); setSelecionado(hoje); }} data-testid="agenda-hoje">Hoje</button>
            <button className="ag-icon" onClick={() => setRef(passo(v, ref0, -1, verMais))} aria-label="Anterior" data-testid="agenda-anterior"><CaretLeft className="ic" /></button>
            <button className="ag-icon" onClick={() => setRef(passo(v, ref0, 1, verMais))} aria-label="Próximo" data-testid="agenda-proximo"><CaretRight className="ic" /></button>
            <h2 className="lbl" style={{ margin: "0 4px" }} data-testid="agenda-titulo-visao">{tituloDaVisao(v, ref0, verMais)}</h2>
            <span className="gap" />
            {equipe && (me?.lojas.length ?? 0) > 1 && (
              <select className="ag-loja" value={lojaSel} onChange={(e) => setLojaSel(e.target.value)} aria-label="Filtrar por loja" data-testid="agenda-loja">
                <option value="">Todas as lojas</option>
                {me!.lojas.map((l) => <option key={l.id} value={l.id}>{l.nome}</option>)}
              </select>
            )}
            {modo !== "desktop" && <button className="btn" onClick={() => setFiltros(true)} data-testid="agenda-filtros"><Funnel className="ic" />Camadas</button>}
            <span className="seg" role="group" aria-label="Visão">
              {VISOES.map((o) => (
                <button key={o.v} type="button" aria-pressed={v === o.v} onClick={() => { setVisao(o.v); setVerMais(0); }} data-testid={`agenda-visao-${o.v}`}>{o.r}</button>
              ))}
            </span>
          </div>
          {dados.isError && !dados.data ? (
            <Empty title="Não foi possível carregar a agenda" text="Tente novamente em instantes." />
          ) : !dados.data ? (
            <Spinner />
          ) : (
            <>
              {camadas.some((c) => c.estado === "indisponivel") && (
                <p className="alert warn" role="status" style={{ marginBottom: 10 }}>{camadas.filter((c) => c.estado === "indisponivel").map((c) => c.nome).join(", ")}: não foi possível consultar agora. O restante da agenda permanece disponível.</p>
              )}
              {compacto && v !== "lista" && v !== "mes" && (
                <div className="ag-strip">
                  {diasDe(inicioSemana(ref0), 7).map((d) => (
                    <button key={d} type="button" className={`${d === hoje ? "today" : ""} ${d === ref0 ? "sel" : ""}`} onClick={() => setRef(d)} aria-label={diaLongo(d)}>
                      {DOW[diaSemana(d)]}<b>{Number(d.slice(8))}</b>
                    </button>
                  ))}
                </div>
              )}
              {v === "lista" ? (
                <>
                  <Lista dias={diasDe(base.de, diasDaLista(verMais))} itens={itens} onAbrir={setDetalhe} onConcluir={(it) => concluirRapido.mutate(it)} vazio={vazio} />
                  {verMais < 2 && <div style={{ textAlign: "center", marginTop: 12 }}><button className="btn" onClick={() => setVerMais(verMais + 1)}>Ver mais 30 dias</button></div>}
                </>
              ) : v === "mes" ? (
                <>
                  <Mes ref0={ref0} itens={itens} hoje={hoje} selecionado={selecionado} onSelecionar={(d) => setSelecionado(d)} onAbrir={setDetalhe} drag={arrastar} />
                  {compacto && (
                    <div className="ag-cal" style={{ marginTop: 12 }}>
                      <div className="ag-lday">{diaLongo(selecionado)}</div>
                      {itensDoDia(selecionado).length ? itensDoDia(selecionado).map((i) => <Linha key={chaveItem(i)} it={i} onAbrir={setDetalhe} onConcluir={(it) => concluirRapido.mutate(it)} />) : <div className="ag-vazio"><p>Nenhum item neste dia.</p></div>}
                    </div>
                  )}
                </>
              ) : compacto ? (
                <div className="ag-cal">
                  <div className="ag-lday">{diaLongo(ref0)}</div>
                  {itensDoDia(ref0).length ? itensDoDia(ref0).map((i) => <Linha key={chaveItem(i)} it={i} onAbrir={setDetalhe} onConcluir={(it) => concluirRapido.mutate(it)} />) : vazio}
                </div>
              ) : (
                <Grade dias={dias} itens={itens} hoje={hoje} onAbrir={setDetalhe} onNovo={(d, min) => can("agenda.editar") && !equipe && novo({ dia: d, horaIni: `${String(Math.floor(min / 60)).padStart(2, "0")}:${String(min % 60).padStart(2, "0")}` })} drag={arrastar} />
              )}
              <div className="ag-legenda">
                {CAMADAS.filter((c) => camadas.find((x) => x.chave === c.chave)?.estado === "ok" && camadas.find((x) => x.chave === c.chave)!.quantidade > 0).map((c) => (
                  <span key={c.chave} style={{ ["--lc" as string]: c.cor }}><i />{c.nome}</span>
                ))}
                <span><Lock size={12} /> Itens do sistema são somente para leitura: abrem o registro de origem</span>
              </div>
            </>
          )}
        </div>
      </div>
      {arrastar.dica && <div className="ag-dica" style={{ left: arrastar.dica.x, top: arrastar.dica.y }}>{arrastar.dica.texto}</div>}
      {can("agenda.editar") && !equipe && <button className="ag-fab" onClick={() => novo({ dia: ref0 })} aria-label="Novo item" data-testid="agenda-fab"><Plus size={24} /></button>}
      <AssinarCalendario aberto={assinar} onFechar={() => setAssinar(false)} />
      <GoogleAgenda provedor={google ?? "google"} aberto={google !== null} onFechar={() => setGoogle(null)} />
      <Sheet open={filtros} onClose={() => setFiltros(false)} title="Camadas e calendário">
        <div className="ag-folha">{lateral}</div>
      </Sheet>
      <DetalheItem item={detalhe} onFechar={() => setDetalhe(null)} onEditar={(it) => { setDetalhe(null); setForm({ item: it }); }} />
      <FormularioItem aberto={!!form} onFechar={() => setForm(null)} item={form?.item} rascunho={form?.rascunho} />
    </>
  );
}
