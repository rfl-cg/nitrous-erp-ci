// CEL-01: a casca do celular — o alto da tela, a barra de baixo e o que abre por cima (Menu, módulo, conta, leitor,
// «Criar novo»). O computador e o tablet não baixam este pedaço. Quem vê o quê sai de `barra-regras.ts`.
import {
  ArrowCircleDown, ArrowCircleUp, ArrowLeft, Barcode, CalendarCheck, CaretDown, ClipboardText, House, List, ListChecks, MagnifyingGlass,
  Package, Plus, Receipt, ShoppingCartSimple, Sparkle, Truck, Users, Wallet, type Icon,
} from "@phosphor-icons/react";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { lazy, Suspense, useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { capitalizar, fmtDiaSemanaMes, hojeISO } from "../../lib/datas";
import { maskCNPJ } from "../../lib/format";
import { gereGrupoEconomico, useCan, useMe } from "../../lib/session";
import { useArmazem } from "../../lib/store-externo";
import { useToast } from "../../ui/ui";
import { BarraInferior, type Lugar } from "../../ui/celular/Barra";
import { nomesRepetidos } from "../loja-marca-regras";
import { MarcaLoja } from "../MarcaLoja";
import { itemAtivo } from "../menu-regras";
import { podeUsarCampo } from "../modo-campo";
import { modulos } from "../modules";
import { devolverFoco } from "../devolver-foco";
import { Sino } from "../Sino";
import type { TamanhoTela } from "../tamanho-pref";
import { trocando } from "../troca";
import { useEmTarefa } from "./em-tarefa";
import { barraDe, CRIAR_NOVO, lugarAtivo, type Icone, type Lugar as LugarDaRegra } from "./barra-regras";
import { Sobreposta } from "./Sobreposta";
import { CorpoDoMenu, CorpoDoModulo, type Ir } from "./TelaMenu";
import { guardarTelaRecente, useTelasRecentes } from "./telas-recentes";
import "../lojas.css";
import "./casca-celular.css";

const TelaConta = lazy(() => import("./TelaConta").then((m) => ({ default: m.CorpoDaConta })));
const FolhaNovo = lazy(() => import("./FolhaNovo"));
const LeituraDeCodigo = lazy(() => import("./TelaLeitor"));
const carregarMenuVendaExterna = () => import("./MenuVendaExterna");
const MenuVendaExterna = lazy(carregarMenuVendaExterna);
const FolhaLojas = lazy(() => import("./FolhaLojas"));
const TrocarSenha = lazy(() => import("../TrocarSenha").then((m) => ({ default: m.TrocarSenha })));
const DuasEtapasModal = lazy(() => import("../DuasEtapas"));
const CelularModal = lazy(() => import("../Celular"));
const MinhaIAModal = lazy(() => import("../MinhaIA"));
const GrupoEconomico = lazy(() => import("../GrupoEconomico"));
const AjudaGaveta = lazy(() => import("../../ajuda/AjudaGaveta"));

const ICONES: Record<Exclude<Icone, "modulo">, Icon> = {
  inicio: House, hoje: CalendarCheck, vendas: Receipt, financeiro: Wallet, clientes: Users, pedidos: ClipboardText,
  "a-pagar": ArrowCircleUp, "a-receber": ArrowCircleDown, produtos: Package, contagens: ListChecks, entregas: Truck,
  catalogo: Package, menu: List, novo: Plus, vender: ShoppingCartSimple, "ler-codigo": Barcode,
};

type Camada = { tipo: "menu" } | { tipo: "modulo"; id: string; raiz: boolean } | { tipo: "conta" } | { tipo: "ler" };

export type CascaCelularProps = {
  /** O alto padrão (loja, busca, avisos). O Modo vendedor tem o dele. */
  topo?: boolean;
  /** Contagens sobre os lugares da barra (itens do pedido, pedidos por enviar). */
  selos?: Partial<Record<string, number>>;
  /** Quem só tem o Modo vendedor não tem o que buscar no ERP. */
  onBusca?: () => void;
  onAssistente?: () => void;
  assistenteAberto?: boolean;
  pendenteIA?: boolean;
  /** Ao abrir o Sino: fecha o que estiver por cima. */
  onAvisos?: () => void;
  onAjuda?: () => void;
  onReportar?: () => void;
  onSair: () => void;
  tema: string;
  onTema: (t: "light" | "dark") => void;
  onLoja: (id: string, nome: string) => void;
  tamanho?: TamanhoTela;
  atualizacao?: { resumo: string; aoTocar: () => void };
  /** O que o Modo vendedor acrescenta ao fim do Menu. */
  menuExtra?: ReactNode;
  /** Uma faixa presa em cima da barra (o pedido em andamento): as duas são uma peça só. */
  acima?: ReactNode;
};

/** Teclado aberto: o que a janela mostra encolhe bem mais que a barra do navegador. */
function useTecladoAberto() {
  const [aberto, setAberto] = useState(false);
  useEffect(() => {
    const vv = window.visualViewport;
    if (!vv) return;
    const medir = () => setAberto(window.innerHeight - vv.height * vv.scale > 150);
    medir();
    vv.addEventListener("resize", medir);
    return () => vv.removeEventListener("resize", medir);
  }, []);
  return aberto;
}

export default function CascaCelular({ topo = true, selos, onBusca, onAssistente, assistenteAberto, pendenteIA, onAvisos, onAjuda, onReportar, onSair, tema, onTema, onLoja, tamanho, atualizacao, menuExtra, acima }: CascaCelularProps) {
  const { data: me } = useMe();
  const can = useCan();
  const nav = useNavigate();
  const path = useRouterState({ select: (s) => s.location.pathname });
  const search = useRouterState({ select: (s) => s.location.search as Record<string, unknown> });
  const ocupado = useArmazem(trocando);
  const teclado = useTecladoAberto();
  const emTarefa = useEmTarefa();
  const [trocandoLoja, setTrocandoLoja] = useState(false);
  const [pilha, setPilha] = useState<Camada[]>([]);
  const [novo, setNovo] = useState(false);
  const [janela, setJanela] = useState<"senha" | "duas" | "celular" | "ia" | "grupo" | "ajuda" | null>(null);
  const usuario = me?.user_id ?? "";
  const recentes = useTelasRecentes(usuario);
  const toast = useToast();

  // o que o Modo vendedor acrescenta ao Menu vem antes do primeiro toque, para o Menu não se completar depois de aberto
  // o acesso de suporte não abre o Modo vendedor nem guarda nada no aparelho (CD-17)
  const comVendaExterna = !!me && !me.suporte && podeUsarCampo(me);
  useEffect(() => {
    if (!comVendaExterna) return;
    // melhor-esforço: é só adiantar o download; se falhar, o Menu pede de novo ao abrir
    void Promise.all([carregarMenuVendaExterna(), import("../../pages/campo/MaisMeuDia")]).catch(() => {});
  }, [comVendaExterna]);

  const fecharTudo = useCallback(() => {
    setPilha([]);
    setNovo(false);
  }, []);
  const abrir = useCallback((c: Camada) => setPilha((p) => [...p, c]), []);
  const fecharTopo = useCallback(() => setPilha((p) => p.slice(0, -1)), []);

  // mudou de tela por qualquer caminho (link dentro de uma janela, aviso, atalho): o que estava por cima sai
  const caminhoAnterior = useRef(path);
  useEffect(() => {
    if (caminhoAnterior.current !== path) fecharTudo();
    caminhoAnterior.current = path;
  }, [path, fecharTudo]);

  // trocou de empresa (a tela pode continuar no mesmo caminho): o que estava por cima era da anterior
  const dono = me ? `${me.user_id} ${me.empresa}` : "";
  const donoAnterior = useRef(dono);
  useEffect(() => {
    if (!dono) return;
    if (donoAnterior.current && donoAnterior.current !== dono) fecharTudo();
    donoAnterior.current = dono;
  }, [dono, fecharTudo]);

  // Várias camadas fechando juntas (tocar numa tela do Menu): a do topo só devolve o foco a quem a abriu, que sai junto.
  // Sem ninguém com o foco, ele volta ao «Menu» da barra, como voltava ao botão da gaveta.
  const temCamada = pilha.length > 0;
  const tinhaCamada = useRef(false);
  useEffect(() => {
    const menu = document.querySelector<HTMLElement>(".cs-base .cel-lugar:last-child");
    // O «Menu» abre um diálogo: quem lê a tela ouve isso, e useTituloDaRota não leva o foco embora depois de navegar.
    menu?.setAttribute("aria-haspopup", "dialog");
    if (temCamada) {
      tinhaCamada.current = true;
      return;
    }
    if (!tinhaCamada.current) return;
    tinhaCamada.current = false;
    return devolverFoco(menu, ".cs-sobre");
  }, [temCamada]);

  const atual = itemAtivo(modulos, path, search);
  const telaDoMenu = atual?.item?.to === path && path !== "/" ? atual.item : undefined;
  const telaTo = telaDoMenu?.to;
  const telaSearch = JSON.stringify(telaDoMenu?.search ?? null);
  useEffect(() => {
    if (usuario && telaTo) guardarTelaRecente(usuario, { to: telaTo, search: (JSON.parse(telaSearch) as Record<string, string> | null) ?? undefined });
  }, [usuario, telaTo, telaSearch]);

  const ir: Ir = useCallback(
    (to, busca) => {
      const aqui = new URLSearchParams(location.search);
      const igual = location.pathname === to && Object.entries(busca ?? {}).every(([k, v]) => aqui.get(k) === v) && (!!busca || !aqui.size);
      // sem sinal, só as telas do Modo vendedor estão no aparelho: abrir uma do ERP trocaria a casca pela tela de erro
      if (!igual && !navigator.onLine && !/^\/campo(\/|$)/.test(to)) {
        toast(to === "/cadastros/clientes" ? "Sem conexão. A lista de clientes exige internet." : "Sem conexão. Esta tela exige internet.", "erro");
        return;
      }
      fecharTudo();
      // «Novo item» na própria tela troca a entrada do histórico: empilhar deixaria um «voltar» sem efeito
      if (!igual) void nav({ to, search: (busca ?? {}) as never, replace: !!busca?.novo && location.pathname === to });
    },
    [fecharTudo, nav, toast],
  );
  const comTudoFechado = (acao: () => void) => () => {
    fecharTudo();
    acao();
  };

  const podeCriar = CRIAR_NOVO.some((a) => can(a.perm));
  const barra = me ? barraDe({ pessoa: { can, soCampo: me.so_campo }, modulos, caminho: path, podeCriar }).lugares : [];
  const camada = pilha.at(-1);
  const aceso = camada?.tipo === "menu" ? "menu" : camada?.tipo === "ler" ? "ler-codigo" : camada?.tipo === "modulo" && camada.raiz ? (barra.find((l) => l.abre === camada.id)?.id ?? "menu") : camada ? "menu" : lugarAtivo(barra, path, atual?.modulo);

  const tocar = (l: LugarDaRegra) => {
    if (l.to) return ir(l.to, l.busca);
    setNovo(false);
    if (l.acao === "criar") return setNovo(true);
    if (l.acao === "menu") return setPilha((p) => (p.length === 1 && p[0].tipo === "menu" ? [] : [{ tipo: "menu" }]));
    if (l.acao === "ler-codigo") return setPilha([{ tipo: "ler" }]);
    if (l.abre) return setPilha([{ tipo: "modulo", id: l.abre, raiz: true }]);
  };
  const lugares: Lugar[] = barra.map((l) => ({
    id: l.id,
    rotulo: l.rotulo,
    icone: l.icone === "modulo" ? (modulos.find((m) => m.id === l.modulo)?.icon ?? Package) : ICONES[l.icone],
    peso: l.icone === "novo" || l.icone === "ler-codigo" ? "bold" : l.icone === "menu" ? "regular" : "fill",
    href: l.busca ? `${l.to}?${new URLSearchParams(l.busca)}` : l.to,
    destaque: l.destaque,
    // o botão do meio também diz quando a tela é a dele (o «Vender» no Catálogo); o desenho não muda
    ativo: l.destaque ? !camada && l.to === path : aceso === l.id,
    selo: selos?.[l.id],
    aoTocar: () => tocar(l),
  }));
  const barraDeBaixo = (faixa?: ReactNode, tarefa?: boolean) => (
    <div className="cs-barra" data-teclado={teclado ? "" : undefined} data-tarefa={tarefa ? "" : undefined}>
      {faixa}
      <BarraInferior lugares={lugares} />
    </div>
  );

  const loja = me?.loja_atual;
  const cnpj = me?.lojas.find((l) => l.id === loja?.id)?.cnpj;
  const rotuloLoja = loja ? (cnpj ? `${loja.nome}, CNPJ ${maskCNPJ(cnpj)}` : loja.nome) : undefined;
  // o lugar da loja é o círculo do Menu; numa tarefa a barra sai, e o nome no alto é o único caminho para trocar
  const trocaNoAlto = emTarefa && (me?.lojas.length ?? 0) > 1;
  // como no computador: o CNPJ embaixo do nome quando outra loja se chama igual (no Início, no lugar da data)
  const cnpjNoTopo = cnpj && loja && nomesRepetidos(me?.lojas ?? []).has(loja.id) ? maskCNPJ(cnpj) : "";
  const conteudoDaLoja = (
    <>
      <MarcaLoja loja={loja} alt="Logomarca da empresa" />
      <span className="lj-texto">
        <span className="n">{loja?.nome ?? "…"}</span>
        {(cnpjNoTopo || path === "/") && <small>{cnpjNoTopo || capitalizar(fmtDiaSemanaMes(hojeISO(), "long"))}</small>}
      </span>
      {ocupado ? <span className="spinner" aria-hidden /> : trocaNoAlto && <CaretDown className="ic lj-seta" />}
    </>
  );
  const iniciais = (me?.nome ?? "?").split(" ").map((p) => p[0]).slice(0, 2).join("").toUpperCase();

  return (
    <>
      {/* com algo por cima, o que ficou embaixo sai do alcance do dedo e do leitor de tela */}
      <div className="cs-base" inert={pilha.length > 0} aria-hidden={pilha.length > 0 || undefined}>
        {topo && (
          <header className="top cs-topo">
            {trocaNoAlto ? (
              <button type="button" className="lj-atual" data-testid="loja-atual" title={rotuloLoja} aria-label={rotuloLoja && `Trocar de loja (atual: ${rotuloLoja})`} aria-busy={ocupado} onClick={() => setTrocandoLoja(true)}>
                {conteudoDaLoja}
              </button>
            ) : (
              <div className="lj-atual" data-testid="loja-atual" title={rotuloLoja} aria-busy={ocupado}>{conteudoDaLoja}</div>
            )}
            {onBusca && (
              <button type="button" className="icon-btn" aria-label="Busca global" onClick={onBusca} data-testid="busca-global">
                <MagnifyingGlass className="ic" />
              </button>
            )}
            <Sino aoAbrir={() => onAvisos?.()} />
            {onAssistente && (
              <button type="button" className="icon-btn ia-btn" aria-label={pendenteIA ? "Assistente, há uma ação aguardando você" : "Assistente"} aria-pressed={!!assistenteAberto} onClick={onAssistente} data-testid="assistente-ia">
                <Sparkle className="ic" />
                {pendenteIA && <span className="ia-ponto" data-testid="assistente-ia-ponto" aria-hidden />}
              </button>
            )}
          </header>
        )}
        <div className="cel">{barraDeBaixo(acima, emTarefa)}</div>
      </div>

      {pilha.map((c, i) => {
        const coberta = i < pilha.length - 1;
        const voltar = (
          <button type="button" className="cel-topo-bt" aria-label="Voltar" onClick={fecharTopo}>
            <ArrowLeft aria-hidden="true" />
          </button>
        );
        const chave = `${i}:${c.tipo}:${c.tipo === "modulo" ? c.id : ""}`;
        const comum = { onFechar: fecharTopo, rodape: <div className="cel">{barraDeBaixo()}</div>, coberta };
        if (c.tipo === "menu")
          return (
            <Sobreposta
              key={chave}
              {...comum}
              nome="Menu"
              testid="menu-celular"
              topo={
                <header className="cel-topo">
                  <div className="cel-topo-titulo">
                    <h1>Menu</h1>
                  </div>
                  <button type="button" className="cs-avatar" aria-label="Sua conta" onClick={() => abrir({ tipo: "conta" })} data-testid="menu-conta">
                    <span>{iniciais}</span>
                  </button>
                </header>
              }
            >
              <CorpoDoMenu
                ir={ir}
                onModulo={(m) => (!m.grupos && m.to ? ir(m.to) : abrir({ tipo: "modulo", id: m.id, raiz: false }))}
                soVendedor={me?.so_campo}
                onBusca={onBusca && comTudoFechado(onBusca)}
                onAssistente={onAssistente && comTudoFechado(onAssistente)}
                recentes={recentes}
                extra={
                  <>
                    {comVendaExterna && (
                      <Suspense fallback={null}>
                        <MenuVendaExterna ir={ir} naBarra={barra.flatMap((l) => (l.to ? [l.to] : []))} />
                      </Suspense>
                    )}
                    {menuExtra}
                  </>
                }
              />
            </Sobreposta>
          );
        if (c.tipo === "modulo") {
          const m = modulos.find((x) => x.id === c.id);
          if (!m) return null;
          return (
            <Sobreposta
              key={chave}
              {...comum}
              nome={m.label}
              testid="modulo-celular"
              topo={
                <header className={`cel-topo ${c.raiz ? "" : "com-voltar"}`}>
                  {!c.raiz && voltar}
                  <div className="cel-topo-titulo">
                    <h1>{m.label}</h1>
                  </div>
                  {c.raiz && onBusca && (
                    <button type="button" className="cel-topo-bt" aria-label="Busca global" onClick={comTudoFechado(onBusca)}>
                      <MagnifyingGlass aria-hidden="true" />
                    </button>
                  )}
                </header>
              }
            >
              <CorpoDoModulo modulo={m} ir={ir} caminho={path} search={search} />
            </Sobreposta>
          );
        }
        if (c.tipo === "conta")
          return (
            <Sobreposta
              key={chave}
              {...comum}
              nome="Sua conta"
              testid="conta-celular"
              topo={
                <header className="cel-topo com-voltar">
                  {voltar}
                  <div className="cel-topo-titulo">
                    <h1>{me?.nome ?? "Sua conta"}</h1>
                    <p className="cel-topo-sub">{me?.empresa}</p>
                  </div>
                </header>
              }
            >
              <Suspense fallback={<span className="spinner" role="status" aria-label="Carregando" />}>
                <TelaConta
                  me={me}
                  tema={tema}
                  onTema={onTema}
                  tamanho={tamanho}
                  onLoja={(id, nome) => {
                    fecharTudo();
                    onLoja(id, nome);
                  }}
                  onSenha={() => setJanela("senha")}
                  onDuasEtapas={() => setJanela("duas")}
                  onCelular={() => setJanela("celular")}
                  onIA={can("ia.usar") && !me?.so_campo ? () => setJanela("ia") : undefined}
                  onGrupo={gereGrupoEconomico(me) ? () => setJanela("grupo") : undefined}
                  onAjuda={onAjuda ? comTudoFechado(onAjuda) : () => setJanela("ajuda")}
                  onReportar={onReportar && comTudoFechado(onReportar)}
                  onSessoes={me?.so_campo ? undefined : () => ir("/configuracoes/seguranca", { aba: "sessoes" })}
                  onAvisos={me?.so_campo ? undefined : () => ir("/notificacoes")}
                  atualizacao={atualizacao}
                  onSair={onSair}
                />
              </Suspense>
            </Sobreposta>
          );
        return (
          <Sobreposta
            key={chave}
            {...comum}
            nome="Ler código"
            testid="leitor-celular"
            topo={
              <header className="cel-topo com-voltar">
                {voltar}
                <div className="cel-topo-titulo">
                  <h1>Ler código</h1>
                </div>
              </header>
            }
          >
            <Suspense fallback={<span className="spinner" role="status" aria-label="Carregando" />}>
              <LeituraDeCodigo ir={ir} />
            </Suspense>
          </Sobreposta>
        );
      })}

      <Suspense fallback={null}>
        {novo && <FolhaNovo aberta onFechar={() => setNovo(false)} ir={ir} onDocumento={onAssistente && comTudoFechado(onAssistente)} />}
        {trocandoLoja && <FolhaLojas aberta me={me} onFechar={() => setTrocandoLoja(false)} onLoja={onLoja} />}
        {janela === "senha" && <TrocarSenha open onClose={() => setJanela(null)} />}
        {janela === "duas" && <DuasEtapasModal open onClose={() => setJanela(null)} onCelular={() => setJanela("celular")} />}
        {janela === "celular" && <CelularModal open onClose={() => setJanela(null)} />}
        {janela === "ia" && <MinhaIAModal open onClose={() => setJanela(null)} />}
        {janela === "grupo" && <GrupoEconomico onClose={() => setJanela(null)} />}
        {janela === "ajuda" && <AjudaGaveta onFechar={() => setJanela(null)} />}
      </Suspense>
    </>
  );
}
