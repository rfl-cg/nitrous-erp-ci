import { ArrowClockwise, CalendarCheck, Check, Plus, Rows, SlidersHorizontal } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { can, useMe } from "../lib/session";
import { PERM_VER_CUSTO } from "../pages/itens/comum";
import { useConfirm, useToast } from "../ui/ui";
import { painelApi } from "./api";
import { ehStatus } from "../lib/erro";
import { Catalogo } from "./Catalogo";
import { useCatalogo, useDadosPainel, useLayouts } from "./dados";
import { adicionar, clonar, moverAntes, moverPasso, mudarOpcoes, mudarTamanho, mudou, remover } from "./edicao/ops";
import { useArrastar, useFlip } from "./edicao/arrastar";
import { Filtros, type EstadoFiltros } from "./Filtros";
import { DicaHost } from "./graficos";
import { Layouts, SalvarLayout } from "./Layouts";
import { ImplantacaoTopo } from "./Implantacao";
import { Opcoes } from "./Opcoes";
import { usePreferenciaUI } from "../lib/preferencias-ui";
import { dataCurta } from "../lib/datas";
import { SEM_ITENS } from "../lib/sem-itens";
import { ErroCarregar } from "../ui/ErroCarregar";
import { entrarCartoes, primeiroDado, sair } from "./entrada";
import { faixa, rotuloPeriodo } from "./periodo";
import type { Filtros as FiltrosApi, ItemLayout, Modelo, Tamanho, WidgetDef } from "./tipos";
import { Widget, type AcoesEdicao } from "./Widget";
import "./painel.css";

// LX-12: comunicados que pedem atenção, em destaque no topo; um chunk à parte (só a consulta leve, quando há o que mostrar)
const ComunicadosDestaque = lazy(() => import("../pages/ComunicadosDestaque"));
// o formulário de agendamento e o relatorios.css dele (regras sem escopo, como .table-wrap no celular) só carregam ao abrir: na entrada do app vazariam para todas as telas
const AgendarEnvio = lazy(() => import("../pages/relatorios/AgendarEnvio").then((m) => ({ default: m.AgendarEnvio })));

type Camada = null | "catalogo" | "opcoes" | "layouts" | "salvar";

const saudacao = () => { const h = new Date().getHours(); return h < 12 ? "Bom dia" : h < 18 ? "Boa tarde" : "Boa noite"; };

export function Painel() {
  const { data: me } = useMe();
  const navigate = useNavigate();
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node: confirmNode } = useConfirm();
  const catalogoQ = useCatalogo();
  const layoutsQ = useLayouts();
  const grade = useRef<HTMLElement>(null);
  const [implOculta, definirImpl] = usePreferenciaUI("implantacao", { oculta: false });

  // ---------- filtros globais ----------
  const [f, setF] = useState<EstadoFiltros>(() => ({ periodo: "mes", ...faixa("mes"), comparar: "anterior", lojas: [] }));
  const mudarFiltros = (p: Partial<EstadoFiltros>) => setF((a) => {
    const n = { ...a, ...p };
    if (p.periodo && p.periodo !== "custom") Object.assign(n, faixa(p.periodo));
    return n;
  });
  const lojas = me?.lojas ?? SEM_ITENS;
  const filtrosApi: FiltrosApi = useMemo(() => ({ de: f.de, ate: f.ate, comparar: f.comparar, lojas: f.lojas.length ? f.lojas : lojas.map((l) => l.id) }), [f, lojas]);

  // ---------- layout ativo ----------
  const catalogo = catalogoQ.data;
  const defs = useMemo(() => new Map((catalogo ?? []).map((d) => [d.tipo, d])), [catalogo]);
  const modelos = layoutsQ.data?.modelos ?? SEM_ITENS;
  // sem layout padrão, vale o modelo do perfil: o que tem mais widgets liberados para esta pessoa
  const modeloDoPerfil = useMemo<Modelo | undefined>(() => {
    const daApi = modelos.find((m) => `modelo:${m.id}` === layoutsQ.data?.inicial);
    if (daApi) return daApi;
    let melhor: Modelo | undefined, n = -1;
    for (const m of modelos) { const k = m.itens.filter((i) => defs.get(i.tipo)?.permitido).length; if (k > n) { n = k; melhor = m; } }
    return melhor;
  }, [modelos, defs, layoutsQ.data?.inicial]);
  const [escolhido, setEscolhido] = useState<string | null>(null);
  const padrao = layoutsQ.data?.padrao;
  const ativoId = escolhido ?? layoutsQ.data?.inicial ?? null;
  const meuAtivo = ativoId?.startsWith("meu:") ? layoutsQ.data?.layouts.find((l) => l.id === ativoId.slice(4)) : undefined;
  const modeloAtivo = ativoId?.startsWith("modelo:") ? modelos.find((m) => m.id === ativoId.slice(7)) : undefined;
  const itensBase = useMemo<ItemLayout[]>(() => meuAtivo?.itens ?? modeloAtivo?.itens ?? [], [meuAtivo, modeloAtivo]);

  // ---------- edição (rascunho) ----------
  const [rasc, setRasc] = useState<ItemLayout[] | null>(null);
  const editando = rasc !== null;
  const [locais, setLocais] = useState<Record<string, Partial<ItemLayout["opcoes"]>>>({});
  const itens = useMemo(() => rasc ?? itensBase.map((i) => (locais[i.uid] ? mudarOpcoes([i], i.uid, locais[i.uid])[0] : i)), [rasc, itensBase, locais]);
  const permitido = useCallback((i: ItemLayout) => !!defs.get(i.tipo)?.permitido, [defs]);
  const candidatos = useMemo(() => itens.filter(permitido), [itens, permitido]);
  const estado = useDadosPainel(filtrosApi, candidatos, defs, !!catalogo);
  const visiveis = useMemo(() => candidatos.filter((i) => estado.dados?.[i.uid]?.status !== "proibido"), [candidatos, estado.dados]);
  const ocultos = itens.length - visiveis.length + (editando ? 0 : (modeloAtivo?.ocultos ?? 0));
  const [anuncio, setAnuncio] = useState("");
  const [camada, setCamada] = useState<Camada>(null);
  const [agendando, setAgendando] = useState(false);
  const [opcoesUid, setOpcoesUid] = useState<string | null>(null);
  const [ocupado, setOcupado] = useState(false);
  const [erroSalvar, setErroSalvar] = useState("");
  const [foco, setFoco] = useState<string | null>(null);

  const nome = (uid: string) => defs.get(itens.find((i) => i.uid === uid)?.tipo ?? "")?.nome ?? "Widget";
  const posicao = (lista: ItemLayout[], uid: string) => `${nome(uid)} movido para a posição ${lista.filter((i) => visiveis.some((v) => v.uid === i.uid)).findIndex((i) => i.uid === uid) + 1} de ${visiveis.length}`;
  const ehVisivel = useCallback((i: ItemLayout) => visiveis.some((v) => v.uid === i.uid), [visiveis]);

  const entrarEdicao = () => { setRasc(clonar(itensBase.map((i) => (locais[i.uid] ? mudarOpcoes([i], i.uid, locais[i.uid])[0] : i)))); setAnuncio("Modo de edição ativado"); };
  const sairEdicao = () => { setRasc(null); setCamada(null); setOpcoesUid(null); setLocais({}); };
  const cancelar = async () => {
    if (rasc && mudou(rasc, itensBase) && !(await confirm("Descartar alterações?", "Descartar as alterações deste painel?", "Descartar", true))) return;
    sairEdicao();
    toast("Alterações descartadas");
  };
  const restaurar = () => { if (modeloDoPerfil) { setRasc(clonar(modeloDoPerfil.itens)); toast("Padrão do seu perfil restaurado. Cancelar desfaz."); } };

  // foco volta ao ícone de mover depois de reordenar por teclado ou setas
  useEffect(() => {
    if (!foco) return;
    grade.current?.querySelector<HTMLElement>(`[data-uid="${foco}"] [data-acao="mover"]`)?.focus();
    setFoco(null);
  }, [foco, rasc]);

  const mover = useCallback((uid: string, dir: -1 | 1, comFoco = false) => {
    setRasc((a) => {
      if (!a) return a;
      const n = moverPasso(a, uid, dir, ehVisivel);
      if (n !== a) setAnuncio(posicao(n, uid));
      return n;
    });
    if (comFoco) setFoco(uid);
  }, [ehVisivel, visiveis]); // eslint-disable-line react-hooks/exhaustive-deps -- posicao só lê o rascunho; visiveis recria a função quando a grade muda

  const arraste = useArrastar({
    grade, ativo: editando,
    titulo: nome,
    aoMover: (uid, antes) => setRasc((a) => (a ? moverAntes(a, uid, antes) : a)),
    aoTerminar: () => setAnuncio("Widget movido"),
  });
  useFlip(grade, visiveis.map((i) => `${i.uid}${i.tamanho}`).join(","));

  const edicao = useMemo<AcoesEdicao>(() => ({
    mover: (uid, dir) => mover(uid, dir),
    tamanho: (uid: string, t: Tamanho) => setRasc((a) => (a ? mudarTamanho(a, uid, t) : a)),
    opcoes: (uid) => { setOpcoesUid(uid); setCamada("opcoes"); },
    remover: (uid) => { toast(`«${nome(uid)}» removido. Cancelar desfaz.`); setRasc((a) => (a ? remover(a, uid) : a)); },
    arrastar: arraste.iniciar,
    teclado: (e, uid) => {
      const k = e.key;
      if (k === "ArrowUp" || k === "ArrowLeft") { e.preventDefault(); mover(uid, -1, true); }
      else if (k === "ArrowDown" || k === "ArrowRight") { e.preventDefault(); mover(uid, 1, true); }
    },
  }), [mover, arraste.iniciar]); // eslint-disable-line react-hooks/exhaustive-deps -- nome e toast mudam a cada render; as ações só mudam com mover e o arraste

  const aoOpcao = useCallback((uid: string, o: Partial<ItemLayout["opcoes"]>) => {
    if (rasc) setRasc((a) => (a ? mudarOpcoes(a, uid, o) : a));
    else setLocais((l) => ({ ...l, [uid]: { ...l[uid], ...o } }));
  }, [rasc]);

  const abrir = useCallback((rota: string) => {
    const [to, qs] = rota.split("?");
    void navigate(qs ? ({ to, search: Object.fromEntries(new URLSearchParams(qs)) } as never) : { to: rota as never });
  }, [navigate]);

  const adicionarWidget = (d: WidgetDef) => {
    // o checklist de implantação fica no topo, fora do layout: «Adicionar» só o traz de volta
    if (d.tipo === "implantacao") {
      definirImpl({ oculta: false });
      toast(implOculta.oculta ? "Checklist de implantação de volta ao topo do Painel" : "O checklist de implantação já está no topo do Painel");
      return;
    }
    const [lista, novo] = adicionar(rasc ?? [], d);
    setRasc(lista);
    toast(`«${d.nome}» adicionado ao fim do painel`);
    setAnuncio(`${d.nome} adicionado`);
    requestAnimationFrame(() => grade.current?.querySelector<HTMLElement>(`[data-uid="${novo.uid}"]`)?.scrollIntoView({ block: "center" }));
  };

  // ---------- salvar, abrir, excluir, padrão ----------
  const salvar = async ({ nome: n, padrao: p, novo }: { nome: string; padrao: boolean; novo: boolean }) => {
    if (!rasc) return;
    setOcupado(true);
    setErroSalvar("");
    try {
      let l;
      if (meuAtivo && !novo) {
        l = await painelApi.atualizarLayout(meuAtivo.id, n, rasc);
        if (p !== (padrao === meuAtivo.id)) await painelApi.definirPadrao(meuAtivo.id, p);
      } else l = await painelApi.criarLayout(n, rasc, p);
      await qc.invalidateQueries({ queryKey: ["painel", "layouts"] });
      setEscolhido(`meu:${l.id}`);
      sairEdicao();
      toast(`Layout «${n}» salvo`);
    } catch (e) {
      setErroSalvar(ehStatus(e, 409) ? "Já existe um layout com esse nome." : (e as Error).message || "Não foi possível salvar o layout.");
    } finally {
      setOcupado(false);
    }
  };
  const excluir = async (id: string) => {
    const l = layoutsQ.data?.layouts.find((x) => x.id === id);
    if (!(await confirm("Excluir o layout?", `Excluir o layout «${l?.nome}»? Esta ação não pode ser desfeita.`, "Excluir", true))) return;
    await painelApi.excluirLayout(id);
    if (ativoId === `meu:${id}`) setLocais({}); // antes de reler os layouts: a aba escolhida aqui não vale no layout que vai abrir
    await qc.invalidateQueries({ queryKey: ["painel", "layouts"] });
    if (ativoId === `meu:${id}`) setEscolhido(null);
    toast("Layout excluído");
  };
  const tornarPadrao = async (id: string, p: boolean) => {
    const l = layoutsQ.data?.layouts.find((x) => x.id === id);
    if (!l) return;
    await painelApi.definirPadrao(id, p);
    if (!escolhido) setLocais({}); // sem escolha feita, o layout aberto é o padrão, e ele acabou de mudar
    await qc.invalidateQueries({ queryKey: ["painel", "layouts"] });
    toast(p ? "Layout definido como padrão" : "Modelo do seu perfil restaurado como padrão");
  };

  // ---------- entrada (RV-05): cascata dos cartões e, com o primeiro dado, números e barras; só na primeira carga ----------
  const carregandoGrade = !catalogo || !layoutsQ.data;
  useLayoutEffect(() => { if (!carregandoGrade && grade.current) entrarCartoes(grade.current); }, [carregandoGrade]);
  useEffect(() => { if (estado.dados) primeiroDado(); }, [estado.dados]);
  useEffect(() => sair, []);
  const periodoRotulo = f.periodo === "custom" ? `${dataCurta(f.de)} a ${dataCurta(f.ate)}` : rotuloPeriodo(f.periodo);

  const podeCustos = !!me && can(me, PERM_VER_CUSTO);
  const soSuas = !!me && can(me, "relatorios.vendas.ver") && !can(me, "vendas.comissoes.todos");
  // UX-32: catálogo ou layouts que falharam sem dado em cache não podem deixar o esqueleto girando para sempre nem cair no «Nenhum widget disponível»
  const gradeFalhou = (catalogoQ.isError && !catalogo) || (layoutsQ.isError && !layoutsQ.data);
  const falhaGrade = { error: catalogoQ.error ?? layoutsQ.error, refetch: () => Promise.all([catalogoQ.isError && catalogoQ.refetch(), layoutsQ.isError && layoutsQ.refetch()]) };
  const carregando = carregandoGrade && !gradeFalhou;
  const opcoesItem = itens.find((i) => i.uid === opcoesUid);
  const nomeAtivo = meuAtivo?.nome ?? modeloAtivo?.nome ?? "";

  return (
    <div className={`painel ${editando ? "editando" : ""}`}>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">{me?.loja_atual.nome}</div>
          <h1>{saudacao()}, {me?.nome.split(" ")[0]}</h1>
        </div>
        {me && can(me, "cadastros.clientes.criar") && (
          <div className="actions"><Link to="/cadastros/clientes/novo" className="btn primary"><Plus className="ic" />Novo cliente</Link></div>
        )}
      </div>

      <Suspense fallback={null}>
        <ComunicadosDestaque />
      </Suspense>

      <Filtros f={f} onChange={mudarFiltros} lojas={lojas} soSuas={soSuas} />

      {!editando ? (
        <div className="pn-layoutbar">
          <label className="pn-lbl"><Rows className="ic" />Layout
            <select className="pn-sel" aria-label="Layout do painel" value={ativoId ?? ""} onChange={(e) => { setEscolhido(e.target.value); setLocais({}); }}>
              {(layoutsQ.data?.layouts.length ?? 0) > 0 && (
                <optgroup label="Meus layouts">
                  {(layoutsQ.data?.layouts ?? []).map((l) => <option key={l.id} value={`meu:${l.id}`}>{l.nome}{padrao === l.id ? "  (padrão)" : ""}</option>)}
                </optgroup>
              )}
              <optgroup label="Modelos">{modelos.map((m) => <option key={m.id} value={`modelo:${m.id}`}>{m.nome}</option>)}</optgroup>
            </select>
          </label>
          {ocultos > 0 && <span className="pn-nota" role="status">{ocultos} widget{ocultos > 1 ? "s" : ""} do modelo oculto{ocultos > 1 ? "s" : ""} por falta de permissão</span>}
          <span className="pn-esp" />
          <button type="button" className="btn" onClick={() => void estado.atualizar()} aria-label="Atualizar os dados"><ArrowClockwise className="ic" />Atualizar</button>
          <button type="button" className="btn" onClick={() => setAgendando(true)} disabled={!meuAtivo} title={meuAtivo ? undefined : "Salve este layout em «Meus layouts» para agendar o envio."} data-testid="painel-agendar"><CalendarCheck className="ic" />Agendar envio</button>
          <button type="button" className="btn" onClick={() => setCamada("layouts")}>Meus layouts</button>
          <button type="button" className="btn primary" onClick={entrarEdicao} disabled={carregando}><SlidersHorizontal className="ic" />Personalizar</button>
        </div>
      ) : (
        <div className="pn-editbar" role="region" aria-label="Edição do painel">
          <span className="dica"><b>Modo de edição.</b> Arraste pelo ícone ⋮⋮, use as setas, altere o tamanho (S, M, L) ou abra as opções. Nada é salvo até você tocar em Salvar.</span>
          <button type="button" className="btn" onClick={() => setCamada("catalogo")}><Plus className="ic" />Adicionar widget</button>
          <button type="button" className="btn" onClick={restaurar}>Restaurar padrão</button>
          <button type="button" className="btn" onClick={() => void cancelar()}>Cancelar</button>
          <button type="button" className="btn primary" onClick={() => { setErroSalvar(""); setCamada("salvar"); }}><Check className="ic" />Salvar</button>
        </div>
      )}
      <div className="sr" role="status" aria-live="polite">{anuncio}</div>

      <ImplantacaoTopo />
      {meuAtivo && agendando && <Suspense fallback={null}><AgendarEnvio aberto={agendando} onFechar={() => setAgendando(false)} nomeSugerido={`Painel · ${meuAtivo.nome}`} origem={{ tipo: "painel", layoutId: meuAtivo.id }} /></Suspense>}

      <section ref={grade} className="pn-grade-w" aria-label="Widgets" aria-busy={carregando}>
        {carregando && [0, 1, 2, 3].map((i) => <div key={i} className="pn-w" data-tam="S"><div className="pn-head" /><div className="pn-corpo"><div className="pn-skel" role="status" aria-label="Carregando"><i style={{ width: "70%" }} /><i style={{ width: "50%" }} /></div></div></div>)}
        {gradeFalhou && <div style={{ gridColumn: "1 / -1" }}><ErroCarregar q={falhaGrade} oque="os widgets do painel" /></div>}
        {!carregandoGrade && visiveis.map((i, k) => (
          <Widget key={i.uid} item={i} def={defs.get(i.tipo)!} dado={estado.dados?.[i.uid]} indice={k} total={visiveis.length} editando={editando}
            comparar={filtrosApi.comparar} periodo={periodoRotulo} arrastando={arraste.arrastando === i.uid} onAbrir={abrir} onOpcao={aoOpcao} onTentar={() => void estado.tentarDeNovo(i)} edicao={edicao} />
        ))}
        {!carregandoGrade && visiveis.length === 0 && (
          <div className="pn-vazio" style={{ gridColumn: "1 / -1" }}>
            <b>{editando ? "Painel vazio" : "Nenhum widget disponível"}</b>
            {editando ? "Use «Adicionar widget» para montar o seu painel." : "Este layout não tem widgets liberados para o seu acesso. Selecione outro layout ou personalize."}
          </div>
        )}
      </section>
      {estado.erro && !estado.dados && <div className="pn-erro" role="alert"><b>Não foi possível carregar o painel</b><button type="button" className="btn" onClick={() => void estado.tentarDeNovo()}>Tentar novamente</button></div>}

      <Catalogo open={camada === "catalogo"} onClose={() => setCamada(null)} catalogo={catalogo ?? []} itens={itens} onAdd={adicionarWidget} />
      <Opcoes open={camada === "opcoes"} onClose={() => setCamada(null)} def={opcoesItem ? defs.get(opcoesItem.tipo) : undefined} item={opcoesItem} onChange={(o) => opcoesUid && aoOpcao(opcoesUid, o)} temCustos={podeCustos} />
      <Layouts open={camada === "layouts"} onClose={() => setCamada(null)} dados={layoutsQ.data} ativo={ativoId ?? ""}
        onAbrir={(id) => { setEscolhido(id); setLocais({}); setCamada(null); toast("Layout aberto"); }} onExcluir={(id) => void excluir(id)} onPadrao={(id, p) => void tornarPadrao(id, p)} />
      <SalvarLayout open={camada === "salvar"} onClose={() => setCamada(null)} nomeInicial={meuAtivo?.nome ?? "Meu painel"} existente={!!meuAtivo} padraoInicial={!!meuAtivo && padrao === meuAtivo.id} ocupado={ocupado} erro={erroSalvar} onSalvar={(p) => void salvar(p)} />
      {confirmNode}
      <DicaHost />
      {arraste.fantasma && createPortal(
        <div ref={arraste.fantasmaRef} className="pn-fantasma" style={{ width: arraste.fantasma.w, height: arraste.fantasma.h }} aria-hidden="true">
          <b>{nome(arraste.fantasma.uid)}</b><span>Solte na posição desejada</span>
        </div>, document.body)}
      <span className="sr" data-testid="pn-layout-ativo">{nomeAtivo}</span>
    </div>
  );
}
