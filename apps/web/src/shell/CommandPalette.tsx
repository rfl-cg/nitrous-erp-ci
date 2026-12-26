import { AddressBook, ArrowLeft, ChatCenteredDots, FileArrowUp, GearSix, MagnifyingGlass, Package, PlugsConnected, Plus, Printer, Sparkle, Tag, Truck, User, UsersThree, XCircle } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, useCan } from "../lib/session";
import { useLayer } from "../ui/layers";
import { AUTOMATICO, ESCOLHAS, rotuloDoTamanho } from "../lib/tamanho-tela";
import type { TamanhoTela } from "./tamanho-pref";
import { abrirAssistente } from "../assistente-ia/eventos";

import { Sheet } from "../ui/Sheet";
import { buscarNoMenu } from "./menu-regras";
import { gruposVisiveis, modulos, moduloVisivel, nomeCompleto } from "./modules";
import { useModoUI } from "./modo-ui";
import "./command-palette.css";
import { useDebouncedValor } from "../lib/debounce";
import { n2 } from "../lib/numeros";
import { useReiniciarAoTrocar } from "../lib/useReiniciarAoTrocar";

type Item = { id: string; grupo: string; label: string; detalhe?: string; lugar?: string; destino?: string; icon: ReactNode; kbd?: string; go: () => void;
  /** Cadastro ou documento com desenho próprio no lugar do rótulo (celular). */
  corpo?: ReactNode };
export type TamanhoTelaPalavra = Pick<TamanhoTela, "definir" | "cabe" | "automatico">;

export function CommandPalette({ open, onClose, onReportar, tamanho }: { open: boolean; onClose: () => void; onReportar?: () => void; tamanho?: TamanhoTelaPalavra }) {
  const modo = useModoUI();
  const touch = modo !== "desktop";
  const celular = modo === "celular";
  const [q, setQ] = useState("");
  const debounced = useDebouncedValor(q.trim(), 200);
  const [idx, setIdx] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const nav = useNavigate();
  const can = useCan();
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

  const buscar = debounced.length >= 2;
  // CEL-01: no celular os cadastros e os documentos vêm todos da busca global (chunk à parte); no resto, das três consultas de sempre
  const registros = useQuery({
    queryKey: ["cmdk", "celular", debounced],
    enabled: open && celular && buscar,
    queryFn: ({ signal }) => import("./celular/registros-busca").then((m) => m.consultarRegistros(debounced, signal, can("itens.produtos.ver"))),
  });
  // erro-silencioso: busca rápida que soma cadastros aos módulos e ações; se a API falhar, a paleta pode mostrar «Nada encontrado» para o cadastro, mas a lista completa está nas telas de cada cadastro e o resto da paleta segue
  const clientes = useQuery({
    queryKey: ["cmdk", "clientes", debounced],
    enabled: open && !celular && buscar && can("cadastros.clientes.ver"),
    queryFn: () => api.call(api.client.GET("/clientes", { params: { query: { q: debounced, per_page: 5 } } })),
  });
  // erro-silencioso: busca rápida que soma cadastros aos módulos e ações; se a API falhar, a paleta pode mostrar «Nada encontrado» para o cadastro, mas a lista completa está nas telas de cada cadastro e o resto da paleta segue
  const fornecedores = useQuery({
    queryKey: ["cmdk", "fornecedores", debounced],
    enabled: open && !celular && buscar && can("cadastros.fornecedores.ver"),
    queryFn: () => api.call(api.client.GET("/fornecedores", { params: { query: { q: debounced, per_page: 5 } } })),
  });

  // erro-silencioso: busca rápida que soma cadastros aos módulos e ações; se a API falhar, a paleta pode mostrar «Nada encontrado» para o cadastro, mas a lista completa está nas telas de cada cadastro e o resto da paleta segue
  const produtos = useQuery({
    queryKey: ["cmdk", "produtos", debounced],
    enabled: open && !celular && buscar && can("itens.produtos.ver"),
    queryFn: () => api.call(api.client.GET("/produtos", { params: { query: { q: debounced, per_page: 5 } } })),
  });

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
      return [{ id: "menu" + destino, grupo: "Ir para", label: nomeCompleto(item), lugar: grupo ? `${modulo.label} › ${grupo}` : modulo.label, icon: <Icone className="ic" />, go: ir(item.to, item.search) }];
    });
    const pessoas: Item[] = celular ? (registros.data ?? []).map(({ destino, ...r }) => ({ ...r, go: ir(destino) })) : [
      ...(clientes.data?.items ?? []).map((c) => ({ id: "c" + c.id, grupo: "Clientes", label: c.nome, detalhe: c.documento_formatado, icon: <User className="ic" />, go: ir(`/cadastros/clientes/${c.id}`) })),
      ...(fornecedores.data?.items ?? []).map((c) => ({ id: "f" + c.id, grupo: "Fornecedores", label: c.nome, detalhe: c.documento_formatado, icon: <Truck className="ic" />, go: ir(`/cadastros/fornecedores/${c.id}`) })),
      ...(produtos.data?.items ?? []).map((p) => ({ id: "p" + p.id, grupo: "Produtos", label: p.nome, detalhe: `${p.codigo} · R$ ${n2(p.valor_venda)}`, icon: <Package className="ic" />, go: ir(`/itens/produtos/${p.id}`) })),
    ];
    // IA-01: toda frase digitada vira a ação «Pedir ao Assistente: …», sempre o último item da lista
    const frase = q.trim();
    const assistente: Item[] = frase.length >= 3 && can("ia.usar") ? [{ id: "assistente", grupo: "Assistente", label: `Pedir ao Assistente: ${frase.length > 60 ? frase.slice(0, 60) + "…" : frase}`, icon: <Sparkle className="ic" />, go: () => { onClose(); abrirAssistente({ pergunta: frase, enviar: true }); } }] : [];
    return [...pessoas, ...filtradas, ...telas, ...[...reportar, ...aparencia].filter(casa), ...assistente];
    // eslint-disable-next-line react-hooks/exhaustive-deps -- acoes e ir mudam a cada render; a lista só muda com a busca e os dados
  }, [q, celular, registros.data, clientes.data, fornecedores.data, produtos.data, onReportar, onClose, tamanho, can]);

  useReiniciarAoTrocar(itens.length, () => { setIdx(0); });

  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setIdx((i) => Math.min(i + 1, itens.length - 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setIdx((i) => Math.max(i - 1, 0));
    } else if (e.key === "Enter") {
      itens[idx]?.go();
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
          <input ref={input} value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={onKey} placeholder={celular ? "Tela, cliente, produto ou nota" : "Buscar cliente, fornecedor ou ação"} aria-label="Busca global" enterKeyHint={celular ? "search" : undefined} />
          {celular && q && (
            <button type="button" className="cmdk-voltar" aria-label="Limpar busca" onClick={() => { setQ(""); input.current?.focus(); }}><XCircle weight="fill" aria-hidden="true" /></button>
          )}
          <span className="kbd">Esc</span>
        </div>
        <div className="cmdk-list">
          {celular && registros.isError && <div className="g" role="status">Cadastros e documentos sem resposta. Repita a busca.</div>}
          {itens.length === 0 && <div className="g">{celular && registros.isFetching ? "Buscando…" : `Nada encontrado para “${q}”.`}</div>}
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
