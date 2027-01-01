import { AddressBook, ArrowLeft, ChatCenteredDots, FileArrowUp, GearSix, MagnifyingGlass, PlugsConnected, Plus, Printer, Sparkle, Tag, Truck, UsersThree, XCircle } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useCan } from "../lib/session";
import { useLayer } from "../ui/layers";
import { AUTOMATICO, ESCOLHAS, rotuloDoTamanho } from "../lib/tamanho-tela";
import type { TamanhoTela } from "./tamanho-pref";
import { abrirAssistente } from "../assistente-ia/eventos";

import { Sheet } from "../ui/Sheet";
import { buscarNoMenu } from "./menu-regras";
import { gruposVisiveis, modulos, moduloVisivel, nomeCompleto } from "./modules";
import { useModoUI } from "./modo-ui";
import { useServicos } from "./servicos";
import { destinoDoItem } from "./servicos-regras";
import { NAO_INCLUIDO, Trava } from "./Trava";
import "./command-palette.css";
import { useSugestoes } from "../lib/useSugestoes";
import { ComMicrofone } from "../ui/Microfone";
import { useReiniciarAoTrocar } from "../lib/useReiniciarAoTrocar";

type Item = { id: string; grupo: string; label: string; detalhe?: string; lugar?: string; destino?: string; icon: ReactNode; kbd?: string; go: () => void;
  /** SAAS-03: a tela é de serviço fora do plano. */ travado?: boolean;
  /** Cadastro ou documento: desenho próprio no lugar do rótulo. */
  corpo?: ReactNode };
const carregarBusca = () => import("./busca-global");
export type TamanhoTelaPalavra = Pick<TamanhoTela, "definir" | "cabe" | "automatico">;

export function CommandPalette({ open, onClose, onReportar, tamanho }: { open: boolean; onClose: () => void; onReportar?: () => void; tamanho?: TamanhoTelaPalavra }) {
  const modo = useModoUI();
  const touch = modo !== "desktop";
  // CEL-01: no celular a busca é uma tela, com «Voltar» no lugar do ícone e botão de limpar
  const celular = modo === "celular";
  const [q, setQ] = useState("");
  const [idx, setIdx] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const nav = useNavigate();
  const can = useCan();
  const { travaDe, fora } = useServicos();
  const raiz = useRef<HTMLDivElement>(null);
  // Na pilha de camadas: o Esc fecha a que está na frente (a paleta, quando aberta por cima de um Drawer).
  // No toque a folha (Sheet) já entra na pilha.
  // O campo é solto antes de fechar pelo Esc: como a paleta continua montada no computador, o React devolveria o foco a ele no mesmo
  // commit, por cima de quem abriu a busca (SELETOR-63).
  useLayer(open && !touch, raiz, () => { input.current?.blur(); onClose(); }, false);

  useEffect(() => {
    if (open) {
      setQ("");
      setIdx(0);
      setTimeout(() => input.current?.focus(), 20);
    }
  }, [open]);

  const [busca, setBusca] = useState<typeof import("./busca-global")>();
  useEffect(() => {
    if (open && !busca) carregarBusca().then(setBusca).catch(() => {}); // melhor-esforço: a consulta tenta de novo e avisa a falha
  }, [open, busca]);
  const [falhou, setFalhou] = useState(false);
  const { itens: respostas, termo, buscando } = useSugestoes(q, (t, sinal) => carregarBusca().then((m) => m.consultar(t, sinal)), {
    parado: !open,
    min: 2,
    aoResultado: () => setFalhou(false),
    aoErro: () => setFalhou(true),
  });
  useReiniciarAoTrocar(q.trim(), () => { setFalhou(false); });
  const resposta = respostas[0];
  /** O que está na tela ainda é da consulta anterior. */
  const atrasado = termo !== q.trim();

  const ir = (to: string, search?: Record<string, string>) => () => {
    onClose();
    nav({ to, search } as never);
  };
  /** Ação que leva a uma tela: guarda o destino para a busca do menu não repeti-lo. */
  const tela = (to: string, search?: Record<string, string>) => ({ destino: to + (search ? "?" + new URLSearchParams(search) : ""), go: ir(to, search) });
  const acoes: Item[] = [
    { id: "novo-cliente", grupo: "Ações", label: "Novo cliente", icon: <Plus className="ic" />, kbd: "N", go: ir("/cadastros/clientes/novo") },
    { id: "novo-fornecedor", grupo: "Ações", label: "Novo fornecedor", icon: <Plus className="ic" />, go: ir("/cadastros/fornecedores/novo") },
    { id: "novo-funcionario", grupo: "Ações", label: "Novo funcionário", icon: <Plus className="ic" />, go: ir("/cadastros/funcionarios/novo") },
    { id: "importar", grupo: "Ações", label: "Importar clientes de planilha", icon: <FileArrowUp className="ic" />, go: ir("/cadastros/clientes/importar") },
    ...(can("integracoes.ver")
      ? [
          { id: "integracoes", grupo: "Ir para", label: "Central de integrações", icon: <PlugsConnected className="ic" />, ...tela("/configuracoes/integracoes") },
          { id: "conectar-mp", grupo: "Ações", label: "Conectar Mercado Pago", detalhe: "Integrações", icon: <PlugsConnected className="ic" />, go: ir("/configuracoes/integracoes", { app: "mp" }) },
        ]
      : []),
    { id: "clientes", grupo: "Ir para", label: "Clientes", icon: <AddressBook className="ic" />, ...tela("/cadastros/clientes") },
    { id: "fornecedores", grupo: "Ir para", label: "Fornecedores", icon: <Truck className="ic" />, ...tela("/cadastros/fornecedores") },
    { id: "funcionarios", grupo: "Ir para", label: "Funcionários", icon: <UsersThree className="ic" />, ...tela("/cadastros/funcionarios") },
    ...(can("itens.produtos.criar") ? [{ id: "novo-produto", grupo: "Ações", label: "Novo produto", icon: <Plus className="ic" />, go: ir("/itens/produtos/novo") }] : []),
    ...(can("itens.servicos.criar") ? [{ id: "novo-servico", grupo: "Ações", label: "Novo serviço", icon: <Plus className="ic" />, go: ir("/itens/servicos/novo") }] : []),
    ...(can("itens.produtos.ver")
      ? [
          { id: "produtos", grupo: "Ir para", label: "Produtos", icon: <Tag className="ic" />, ...tela("/itens/produtos") },
          { id: "etiquetas", grupo: "Ir para", label: "Imprimir etiquetas", icon: <Printer className="ic" />, ...tela("/itens/etiquetas") },
        ]
      : []),
    { id: "config", grupo: "Ir para", label: "Chaves de API (MCP)", icon: <GearSix className="ic" />, ...tela("/configuracoes/chaves-api") },
  ];

  const itens = useMemo<Item[]>(() => {
    const n = q.toLowerCase();
    const reportar = onReportar ? [{
      id: "reportar", grupo: "Ações", label: "Reportar problema", icon: <ChatCenteredDots className="ic" />,
      go: () => { onClose(); onReportar(); },
    }] : [];
    // A-01: «Tamanho da tela» só aparece na busca (senão são 6 linhas a mais na lista de ações); «zoom» também acha
    const aparencia: Item[] = tamanho && n ? ESCOLHAS.filter((t) => tamanho.cabe(t)).map((t) => ({ id: "tam-" + t, grupo: "Tamanho da tela", label: `Tamanho da tela (zoom): ${rotuloDoTamanho(t, tamanho.automatico)}`, kbd: t === AUTOMATICO ? "Alt 0" : undefined, icon: <MagnifyingGlass className="ic" />, go: () => { onClose(); tamanho.definir(t); } })) : [];
    const casa = (a: Item) => !n || a.label.toLowerCase().includes(n);
    const filtradas = acoes.filter(casa);
    // MENU-62: qualquer tela do menu que a pessoa pode abrir, achada também pelo nome antigo («Itens», «Boletos bancários»)
    const jaListadas = new Set(filtradas.map((a) => a.destino));
    const visiveis = modulos.filter((m) => moduloVisivel(can, m)).map((m) => ({ ...m, grupos: gruposVisiveis(can, m) }));
    const telas: Item[] = buscarNoMenu(visiveis, q).flatMap(({ modulo, grupo, item }) => {
      const destino = item.to + (item.search ? "?" + new URLSearchParams(item.search) : "");
      if (jaListadas.has(destino)) return [];
      const Icone = modulo.icon;
      const trava = travaDe(item);
      return [{ id: "menu" + destino, grupo: "Ir para", label: nomeCompleto(item), lugar: grupo ? `${modulo.label} › ${grupo}` : modulo.label, icon: <Icone className="ic" />, travado: !!trava,
        go: trava ? ir("/servicos/" + trava, { tela: destinoDoItem(item) }) : ir(item.to, item.search) }];
    });
    const achados: Item[] = busca && resposta && !falhou ? busca.registros(resposta, termo).map(({ destino, ...r }) => ({ ...r, go: ir(destino) })) : [];
    // IA-01: toda frase digitada vira a ação «Pedir ao Assistente: …», sempre o último item da lista
    const frase = q.trim();
    const assistente: Item[] = frase.length >= 3 && can("ia.usar") ? [{ id: "assistente", grupo: "Assistente", label: `Pedir ao Assistente: ${frase.length > 60 ? frase.slice(0, 60) + "…" : frase}`, icon: <Sparkle className="ic" />, travado: !!travaDe({ perm: "ia.usar" }),
      go: () => { const trava = travaDe({ perm: "ia.usar" }); onClose(); if (trava) nav({ to: "/servicos/" + trava } as never); else abrirAssistente({ pergunta: frase, enviar: true }); } }] : [];
    // cadastros (cliente, fornecedor, produto) no topo; os demais registros descem, para «vendas» ou «compras» + Enter abrirem a tela
    const cadastro = (a: Item) => /^(clientes|fornecedores|produtos)/.test(a.id);
    return [...achados.filter(cadastro), ...filtradas, ...telas, ...achados.filter((a) => !cadastro(a)), ...[...reportar, ...aparencia].filter(casa), ...assistente];
    // eslint-disable-next-line react-hooks/exhaustive-deps -- acoes e ir mudam a cada render; a lista só muda com a busca e os dados
  }, [q, busca, resposta, termo, falhou, onReportar, onClose, tamanho, can, fora]);

  useReiniciarAoTrocar(itens.map((i) => i.id).join(), () => { setIdx(0); });
  const semelhantes = busca && resposta && !falhou && !atrasado ? busca.avisoDeSemelhantes(resposta, termo) : null;
  const incompletos = falhou
    ? "Cadastros e documentos sem resposta nesta consulta. Repita a busca."
    : busca && resposta ? busca.avisoDeIncompletos(resposta) : null;

  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setIdx((i) => Math.min(i + 1, itens.length - 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setIdx((i) => Math.max(i - 1, 0));
    } else if (e.key === "Enter") {
      // Enter rápido não abre o cadastro que a consulta anterior trouxe
      if (!(idx === 0 && atrasado && itens[0]?.corpo)) itens[idx]?.go();
    } else if (e.key === "Escape") {
      onClose();
    }
  };

  let ultimo = "";
  const content = <>
        <div className="cmdk-input">
          {celular ? (
            <button type="button" className="cmdk-voltar" aria-label="Voltar" onClick={onClose}><ArrowLeft aria-hidden="true" /></button>
          ) : (
            <MagnifyingGlass className="ic" style={{ color: "var(--text-3)", width: 18, height: 18 }} />
          )}
          <ComMicrofone fechado={!open} aoTexto={(t) => { setQ(t); input.current?.focus(); }}>
            <input ref={input} value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={onKey} placeholder={celular ? "Tela, cliente, produto ou nota" : "Buscar cliente, produto ou ação"} aria-label="Busca global" enterKeyHint={celular ? "search" : undefined} />
          </ComMicrofone>
          {celular && q && (
            <button type="button" className="cmdk-voltar" aria-label="Limpar busca" onClick={() => { setQ(""); input.current?.focus(); }}><XCircle weight="fill" aria-hidden="true" /></button>
          )}
          <span className="kbd">Esc</span>
        </div>
        <div className="cmdk-list">
          {incompletos && <div className="g cmdk-aviso" role="status">{incompletos}</div>}
          {semelhantes && <div className="g cmdk-aviso" role="status">{semelhantes}</div>}
          {itens.length === 0 && !incompletos && <div className="g">{buscando || atrasado && q.trim().length >= 2 ? "Buscando…" : `Nada encontrado para “${q}”.`}</div>}
          {itens.map((it, i) => {
            const header = it.grupo !== ultimo ? <div className="g">{it.grupo}</div> : null;
            ultimo = it.grupo;
            return (
              <div key={it.id}>
                {header}
                <div role={touch ? "button" : undefined} tabIndex={touch ? 0 : undefined} onKeyDown={touch ? (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); it.go(); } } : undefined} className={`it ${i === idx ? "act" : ""}`} onMouseEnter={() => setIdx(i)} onClick={it.go}>
                  {it.icon}
                  {it.corpo ?? it.label}
                  {it.detalhe && <small className="mono">{it.detalhe}</small>}
                  {it.lugar && <small>{it.lugar}</small>}
                  {it.kbd && <span className="end kbd">{it.kbd}</span>}
                  {it.travado && <Trava />}
                </div>
              </div>
            );
          })}
        </div>
        <div className="cmdk-foot">
          <span>
            <span className="kbd">↑</span> <span className="kbd">↓</span> navegar
          </span>
          <span>
            <span className="kbd">Enter</span> abrir
          </span>
          <span>
            <span className="kbd">Esc</span> fechar
          </span>
        </div>
      </>;
  // no celular a busca é uma tela: a seta de voltar e o campo tomam o lugar do cabeçalho da folha
  if (touch) return <Sheet open={open} onClose={onClose} title="Paleta de comandos" bare={celular}><div className="cmdk-mobile">{content}</div></Sheet>;
  return (
    <div ref={raiz} className={`cmdk-overlay ${open ? "open" : ""}`} onMouseDown={(e) => e.target === e.currentTarget && onClose()} aria-hidden={!open}>
      <div className="cmdk" role="dialog" aria-label="Paleta de comandos">{content}</div>
    </div>
  );
}
