// Peças da Agenda usadas pelas duas vistas (computador e tablet em Agenda.tsx; celular em celular/AgendaCelular.tsx).
import { CalendarBlank, CaretLeft, CaretRight, Check, Lock, Plus } from "@phosphor-icons/react";
import { useMemo, useRef, useState } from "react";
import { useAgora } from "../../lib/agora";
import { dataCurta } from "../../lib/datas";
import { aoLadoDoPonteiro, emCss } from "../../lib/tamanho-tela";
import { useModoUI } from "../../shell/modo-ui";
import {
  ALTURA_DIA, CAMADAS, camadaDe, chaveItem, diaLongo, diasDe, diaSemana, DOW, HORA_PX, hojeISO, horaDe, iconeDoItem, inicioMes, inicioSemana,
  minutosDoDia, nomeMes, quandoTexto, type Camada, type Item,
} from "./comum";

type Alvo = { dia: string; min?: number };

// ---------- Arrastar para reagendar (mouse; no toque o reagendamento é pelo «Editar») ----------

export function useArrastar(aoSoltar: (it: Item, alvo: Alvo) => void) {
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

export function Chip({ it, onAbrir, drag, grade }: { it: Item; onAbrir: (it: Item) => void; drag?: ReturnType<typeof useArrastar>; grade?: boolean }) {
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

export function Grade({ dias, itens, hoje, onAbrir, onNovo, drag }: { dias: string[]; itens: Item[]; hoje: string; onAbrir: (it: Item) => void; onNovo: (dia: string, min: number) => void; drag: ReturnType<typeof useArrastar> }) {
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

export function Mes({ ref0, itens, hoje, selecionado, onSelecionar, onAbrir, drag }: { ref0: string; itens: Item[]; hoje: string; selecionado: string; onSelecionar: (d: string) => void; onAbrir: (it: Item) => void; drag?: ReturnType<typeof useArrastar> }) {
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
            <div key={d} data-dia={d} className={`ag-mc ${d.slice(0, 7) !== ref0.slice(0, 7) ? "out" : ""} ${d === hoje ? "today" : ""} ${d === selecionado ? "sel" : ""} ${drag?.alvoDia === d ? "drop" : ""}`}>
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

export function Linha({ it, onAbrir, onConcluir }: { it: Item; onAbrir: (it: Item) => void; onConcluir?: (it: Item) => void }) {
  const cam = camadaDe(it.camada);
  const Ic = iconeDoItem(it);
  // no celular o selo não cabe: o atraso e a conclusão são ditos no começo da segunda linha
  const celular = useModoUI() === "celular";
  const resto = [celular && it.concluido ? "Concluído" : "", it.camada === "meus" ? undefined : cam.nome, it.pessoa_nome, it.subtitulo || (it.camada === "meus" ? it.local : ""), it.camada === "meus" && it.fim && !it.dia_todo ? quandoTexto(it) : "", it.meu_papel ? `${it.meu_papel === "atribuido" ? "Atribuída por" : "Convite de"} ${it.dono_nome}` : ""].filter(Boolean).join(" · ");
  const marca = it.camada === "meus" && (!it.somente_leitura || it.pode_concluir) && it.tipo === "tarefa" && !it.concluido && onConcluir;
  return (
    <div style={{ display: "flex", alignItems: "center", borderBottom: "1px solid var(--border)", paddingLeft: marca ? 12 : 0 }}>
      {marca && <button type="button" className="ag-cb" role="checkbox" aria-checked={false} aria-label="Concluir tarefa" onClick={() => onConcluir!(it)} data-testid="agenda-marcar"><Check weight="bold" /></button>}
      <button type="button" className={`ag-lrow ${it.concluido ? "done" : ""} ${it.atrasado ? "atrasado" : ""}`} style={{ ["--lc" as string]: cam.cor, borderBottom: 0 }} onClick={() => onAbrir(it)} data-testid="agenda-item" data-camada={it.camada}>
        <span className="tm">{it.camada === "meus" && !it.dia_todo ? horaDe(it.inicio) : "dia todo"}</span>
        <span className="bar" />
        <span className="mid">
          <b><Ic weight="fill" /><span>{it.titulo}</span></b>
          <small>{celular && it.atrasado && <em className="ag-atraso">{resto ? "Atrasado · " : "Atrasado"}</em>}{resto}</small>
        </span>
        <span className="rt">
          {!celular && it.atrasado && <span className="status s-cancel">Atrasado</span>}
          {it.minha_resposta === "pendente" && <span className="status s-wait ag-pend" data-testid="agenda-pendente">Aceitar?</span>}
          {!celular && it.concluido && <span className="status s-ok">Concluído</span>}
        </span>
      </button>
    </div>
  );
}

export function Lista({ dias, itens, onAbrir, onConcluir, vazio }: { dias: string[]; itens: Item[]; onAbrir: (it: Item) => void; onConcluir: (it: Item) => void; vazio: React.ReactNode }) {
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

export function Lateral({ ref0, onEscolher, camadas, ocultas, onAlternar, pessoas, pessoasSel, onPessoa, onMes }: {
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

export function AgendaVazia({ equipe, onNovo }: { equipe: boolean; onNovo?: () => void }) {
  return (
    <div className="ag-vazio" data-testid="agenda-vazio">
      <CalendarBlank size={32} aria-hidden />
      <h3>Nenhum registro</h3>
      <p>{equipe ? "Nenhuma pessoa tem itens neste período." : "Nenhum item neste período. Crie um compromisso, uma tarefa ou um retorno."}</p>
      {onNovo && <button type="button" className="btn primary" onClick={onNovo}><Plus className="ic" />Novo item</button>}
    </div>
  );
}

export function AvisoDeCamadas({ camadas }: { camadas: Camada[] }) {
  const fora = camadas.filter((c) => c.estado === "indisponivel");
  if (!fora.length) return null;
  return <p className="alert warn" role="status" style={{ marginBottom: 10 }}>{fora.map((c) => c.nome).join(", ")}: não foi possível consultar agora. O restante da agenda permanece disponível.</p>;
}

export function Legenda({ camadas }: { camadas: Camada[] }) {
  return (
    <div className="ag-legenda">
      {CAMADAS.filter((c) => (camadas.find((x) => x.chave === c.chave && x.estado === "ok")?.quantidade ?? 0) > 0).map((c) => (
        <span key={c.chave} style={{ ["--lc" as string]: c.cor }}><i />{c.nome}</span>
      ))}
      <span><Lock size={12} aria-hidden /> Itens do sistema são somente para leitura: abrem o registro de origem</span>
    </div>
  );
}

export function SeletorDeLoja({ lojas, valor, aoMudar }: { lojas: { id: string; nome: string }[]; valor: string; aoMudar: (id: string) => void }) {
  return (
    <select className="ag-loja" value={valor} onChange={(e) => aoMudar(e.target.value)} aria-label="Filtrar por loja" data-testid="agenda-loja">
      <option value="">Todas as lojas</option>
      {lojas.map((l) => <option key={l.id} value={l.id}>{l.nome}</option>)}
    </select>
  );
}
