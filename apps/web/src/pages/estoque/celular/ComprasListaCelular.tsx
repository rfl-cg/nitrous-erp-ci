// Lista de compras no celular (CEL-10, desenhos `vendas`, `filtro` e `selecao`):
// agrupada por data com total do dia, busca, pílulas de situação + «Atrasadas», folha de filtros, seleção em lote,
// sugestão de compra e importação de XML. Tocar numa linha (ou abrir ?compra=) exibe CompraPaginaCelular.
import type { Schemas } from "@nitrous/api-client";
import { DotsThreeVertical, Export, FileCode, ListChecks, Plus, ShoppingCart, Trash, Wrench } from "@phosphor-icons/react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useNavigate, useSearch } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useMemo, useRef, useState } from "react";
import { useAtalhosLista } from "../../../lib/atalhos";
import { useDebouncedValor } from "../../../lib/debounce";
import { brl, contagem } from "../../../lib/format";
import { useCentros, useCustoOculto, useLojas } from "../../../lib/listas-apoio";
import { memoriaDoDia } from "../../../lib/memoria-do-dia";
import { OQUE } from "../../../lib/nomes-apoio";
import { parseNum } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { api, useCan, useMe } from "../../../lib/session";
import { urlExportacao, type FormatoExportacao } from "../../../lib/urlExportacao";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { SemConexao } from "../../../ui/celular/Estados";
import { FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { somar } from "../../../ui/celular/grupos";
import { Linha } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular, porData, TotalDaLista } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, TopoSelecao } from "../../../ui/celular/Topo";
import { useSelecao } from "../../../ui/celular/useSelecao";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { Button } from "../../../ui/ui";
import { useExportacao } from "../../../ui/useExportacao";
import {
  TIPOC,
  useComprasAcoes,
  type RotaCompra,
} from "../comprasRegras";
import {
  estadoInicialCompras,
  filtrosAtivosCompras,
  filtrosDaListaCompras,
  TOM_SITUACAO,
  type EstadoListaCompras,
} from "./comprasFiltros";
import { dataBRd, useSituacoes, VazioPeriodo } from "../comum";
import { CompraPaginaCelular } from "./CompraPaginaCelular";
import { ComprasFiltroCelular } from "./ComprasFiltroCelular";
import "../estoque.css";
import "./compras-celular.css";

type Resumo = Schemas["CompraResumo"];
const SugestaoCompraModal = lazy(() => import("../SugestaoCompra").then((m) => ({ default: m.SugestaoCompraModal })));

const memoria = memoriaDoDia<EstadoListaCompras>();

export default function ComprasListaCelular({ rota, atrasadas = false }: { rota: RotaCompra; atrasadas?: boolean }) {
  const me = useMe().data;
  if (!me) return null;
  const chave = `${me.user_id}:${me.loja_atual.id}:${rota}:${atrasadas ? "1" : "0"}`;
  return <Lista key={chave} rota={rota} atrasadas={atrasadas} chave={chave} />;
}

function Lista({ rota, atrasadas, chave }: { rota: RotaCompra; atrasadas: boolean; chave: string }) {
  const cfg = TIPOC[rota];
  const can = useCan();
  const nav = useNavigate();
  const situacoes = useSituacoes();
  const centros = useCentros();
  const lojas = useLojas();
  const custoOculto = useCustoOculto();
  const exportacao = useExportacao();
  const xml = useRef<HTMLInputElement>(null);

  const search = useSearch({ strict: false }) as { compra?: string; de?: string; ate?: string; loja?: string; loja_id?: string; q?: string; sit?: string; situacao_id?: string; cc?: string; atrasadas?: string };
  const temParamUrl = Boolean(search.de || search.ate || search.loja || search.loja_id || search.q || search.sit || search.situacao_id || search.cc || search.atrasadas);
  const [estado, setEstado] = useState<EstadoListaCompras>(() => (temParamUrl ? estadoInicialCompras(atrasadas) : (memoria.lembrar(chave) ?? estadoInicialCompras(atrasadas))));
  const urlChave = `${search.de ?? ""}|${search.ate ?? ""}|${search.loja ?? ""}|${search.loja_id ?? ""}|${search.q ?? ""}|${search.sit ?? ""}|${search.situacao_id ?? ""}|${search.cc ?? ""}|${search.atrasadas ?? ""}`;
  const urlAnt = useRef(urlChave);
  useEffect(() => {
    if (urlChave === urlAnt.current) return;
    urlAnt.current = urlChave;
    if (temParamUrl) setEstado(estadoInicialCompras(atrasadas));
  }, [urlChave, temParamUrl, atrasadas]);
  useEffect(() => {
    if (!temParamUrl) return;
    void nav({ to: ".", search: (search.compra ? { compra: search.compra } : {}) as never, replace: true });
  }, [temParamUrl, search.compra, nav]);
  useEffect(() => {
    memoria.guardar(chave, estado);
  }, [chave, estado]);
  const muda = (m: Partial<EstadoListaCompras>) => setEstado((e) => ({ ...e, ...m }));

  const [aberto, setAberto] = useState<string | null>(() => new URLSearchParams(window.location.search).get("compra"));
  useEffect(() => {
    if (search.compra) setAberto(search.compra);
  }, [search.compra]);

  const [folha, setFolha] = useState<"" | "mais" | "filtros">("");
  const [sugerindo, setSugerindo] = useState<boolean>();
  const selecao = useSelecao();
  const marcados = useMemo(() => [...selecao.marcados], [selecao.marcados]);

  const busca = useDebouncedValor(estado.q, 250);
  const filtros = filtrosDaListaCompras(estado, busca);
  const exportar = (formato: FormatoExportacao) => exportacao.baixar(urlExportacao(rota, formato, null, filtros), { sucesso: "Arquivo exportado", falha: "Não foi possível exportar." });

  const lista = useQuery({
    queryKey: [rota, busca, estado.sit, estado.cc, estado.produto?.id, estado.loja, estado.soAtrasadas, estado.periodo.de, estado.periodo.ate],
    queryFn: () => api.call(api.client.GET(`/${rota}` as "/compras-produtos", { params: { query: { ...filtros, per_page: 100 } } })),
    placeholderData: keepPreviousData,
  });
  // UX-24: sem a contagem, o atalho «Atrasadas» continua na tela (sem número) para o filtro não sumir
  const nAtrasadas = useQuery({
    queryKey: ["compras-atrasadas", rota],
    enabled: cfg.tipo === "produto",
    queryFn: () => api.call(api.client.GET("/compras-produtos/atrasadas/contagem", { params: { query: {} } })),
  });

  const acoes = useComprasAcoes(rota, () => {
    selecao.sair();
    setAberto(null);
  });

  const itens = lista.data?.items ?? [];
  const soma = itens.reduce((s, c) => s + parseNum(c.total), 0);
  const algumOculto = custoOculto || itens.some((c) => c.valores_ocultos || !c.total);
  const semRede = !lista.data && (lista.isPaused || (lista.isError && ehErroDeRede(lista.error)));
  const podeCriar = can("estoque.compras.criar");
  const novaCompra = () => void nav({ to: `/estoque/${rota}/nova` });
  useAtalhosLista({ novo: podeCriar ? novaCompra : undefined });

  const fecharCompra = () => {
    setAberto(null);
    if (search.compra) void nav({ to: atrasadas ? "/estoque/compras-produtos/atrasadas" : `/estoque/${rota}`, search: {}, replace: true });
  };

  if (aberto) {
    return (
      <>
        <CompraPaginaCelular rota={rota} id={aberto} aoVoltar={fecharCompra} trocarSituacao={acoes.trocarSituacao} excluir={acoes.excluir} />
        {acoes.node}
        {acoes.gerenteNode}
      </>
    );
  }

  const podeSelecionar = can("estoque.compras.excluir") && itens.length > 0;
  const ativos = filtrosAtivosCompras(estado);
  const comFiltro = Boolean(busca || estado.sit || ativos || estado.soAtrasadas);
  const limpar = () => muda({ ...estadoInicialCompras(atrasadas, ""), periodo: estado.periodo });

  const vazio = (
    <VazioPeriodo
      periodo={estado.periodo}
      ultimoEm={lista.data?.ultimo_em}
      oque={cfg.tipo === "produto" ? "compra" : "compra de serviço"}
      artigo="a"
      onVer={(periodo) => muda({ periodo, soAtrasadas: false })}
      icon={cfg.tipo === "produto" ? <ShoppingCart className="ic" /> : <Wrench className="ic" />}
      acao={
        comFiltro ? (
          <button type="button" className="btn ghost" onClick={limpar}>
            Limpar filtros
          </button>
        ) : podeCriar ? (
          <button type="button" className="btn primary" onClick={novaCompra} data-testid="nova-compra">
            <Plus className="ic" />
            Nova {cfg.tipo === "produto" ? "compra" : "compra de serviço"}
          </button>
        ) : undefined
      }
    />
  );

  const acoesMais: AcaoDaFolha[] = [
    ...(podeCriar ? [{ rotulo: "Nova compra", icone: Plus, aoTocar: novaCompra }] : []),
    ...(cfg.tipo === "produto" ? [{ rotulo: "Sugestão de compra", icone: ShoppingCart, aoTocar: () => setSugerindo(true) }] : []),
    ...(cfg.tipo === "produto" && can("estoque.compras.importar") ? [{ rotulo: "Importar XML", icone: FileCode, aoTocar: () => xml.current?.click() }] : []),
    ...(can("fiscal.compras.ver") ? [{ rotulo: "Notas de compras", icone: FileCode, aoTocar: () => void nav({ to: "/fiscal/notas-compras" }) }] : []),
    ...(podeSelecionar ? [{ rotulo: "Selecionar", icone: ListChecks, aoTocar: () => selecao.entrar() }] : []),
    ...(can("estoque.compras.exportar")
      ? [
          { rotulo: exportacao.baixando ? "Exportando CSV…" : "Exportar CSV", icone: Export, aoTocar: () => void exportar("csv") },
          { rotulo: exportacao.baixando ? "Exportando Excel…" : "Exportar Excel", icone: Export, aoTocar: () => void exportar("xlsx") },
        ]
      : []),
  ];

  const n = marcados.length;
  const somaMarcados = somar(itens.filter((c) => selecao.marcados.has(c.id)), (c) => (c.valores_ocultos ? 0 : c.total));
  const temAtrasadas = cfg.tipo === "produto" && ((nAtrasadas.data?.total ?? 0) > 0 || estado.soAtrasadas || nAtrasadas.isError);
  const pilulas = [
    { valor: "", rotulo: "Todas" },
    ...(situacoes.data ?? []).map((s) => ({ valor: s.id, rotulo: s.nome })),
  ];

  const linha = (c: Resumo) => (
    <Linha
      testid="linha-compra"
      titulo={c.fornecedor_nome}
      secundaria={<DetalhesCompra c={c} />}
      valor={custoOculto || c.valores_ocultos || !c.total ? "—" : brl(c.total)}
      situacao={{ texto: c.situacao.nome, tom: TOM_SITUACAO[c.situacao.cor] ?? "neutro" }}
      aoTocar={() => setAberto(c.id)}
      selecao={selecao.daLinha(c.id)}
      aoSegurar={podeSelecionar ? () => selecao.entrar(c.id) : undefined}
    />
  );

  return (
    <div className="cmp-cel">
      <Tela
        nome={rota}
        testid="lista-compras-celular"
        topo={
          selecao.ativa ? (
            <TopoSelecao
              titulo={contagem(n, "compra selecionada", "compras selecionadas")}
              aoFechar={selecao.sair}
              aoSelecionarTodos={() => selecao.alternarTodos(itens.map((c) => c.id))}
              rotuloTodos="Selecionar todas"
            />
          ) : (
            <Topo
              titulo={cfg.titulo}
              subtitulo={estado.soAtrasadas ? "Atrasadas" : estado.periodo.rotulo}
              aoTocarSubtitulo={() => setFolha("filtros")}
              acoes={acoesMais.length > 0 ? [{ rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setFolha("mais") }] : undefined}
            />
          )
        }
        rodape={
          selecao.ativa ? (
            <RodapeTarefa
              resumo={{ rotulo: contagem(n, "compra", "compras"), valor: algumOculto ? "—" : brl(somaMarcados) }}
              acao={{
                id: "excluir-compras",
                rotulo: "Excluir selecionadas",
                icone: Trash,
                aoTocar: () => acoes.excluir(marcados),
                carregando: acoes.excluindo,
                rotuloCarregando: "Excluindo…",
                falta: n ? undefined : { texto: "Selecione uma compra", ir: () => undefined },
              }}
            />
          ) : undefined
        }
      >
        {/* Input oculto para «Importar XML» via folha Mais ações ou testes */}
        {cfg.tipo === "produto" && can("estoque.compras.importar") && (
          <input
            ref={xml}
            type="file"
            accept=".xml,text/xml"
            hidden
            onChange={(e) => {
              const arq = e.target.files?.[0];
              e.target.value = "";
              if (arq) void acoes.lerXML(arq);
            }}
            data-testid="arquivo-xml"
          />
        )}

        {!semRede && !selecao.ativa && (
          <BuscaCelular
            rotulo="Fornecedor, número ou nº da NF-e"
            valor={estado.q}
            aoMudar={(q) => muda({ q })}
            aoFiltrar={() => setFolha("filtros")}
            filtrosAtivos={ativos + (estado.sit ? 1 : 0) + (estado.soAtrasadas ? 1 : 0)}
          />
        )}

        <div className="cmp-pilulas" hidden={semRede || selecao.ativa}>
          <Pilulas
            rotulo="Situação"
            opcoes={pilulas}
            valor={estado.soAtrasadas ? null : estado.sit}
            aoEscolher={(sit) => muda({ sit: sit === estado.sit ? "" : sit, soAtrasadas: false })}
          />
          {temAtrasadas && (
            <button
              type="button"
              className={`cp-chip ${estado.soAtrasadas ? "ativo" : ""}`}
              aria-pressed={estado.soAtrasadas}
              onClick={() => muda({ soAtrasadas: !estado.soAtrasadas })}
              data-testid="filtro-compras-atrasadas"
              title={nAtrasadas.isError && nAtrasadas.data === undefined ? "Não foi possível contar as compras atrasadas; o filtro funciona." : undefined}
            >
              Atrasadas <span className="cel-pilula-n">{nAtrasadas.isError && nAtrasadas.data === undefined ? "—" : (nAtrasadas.data?.total ?? 0)}</span>
            </button>
          )}
          {cfg.tipo === "produto" && (
            <button type="button" className="cmp-atalho-pill" onClick={() => setSugerindo(true)} data-testid="sugestao-de-compra">
              <ShoppingCart className="ic" aria-hidden="true" />
              Sugestão de compra
            </button>
          )}
        </div>

        {semRede ? (
          <>
            <SemConexao detalhe="A lista de compras aparece quando a conexão voltar." />
            <Button type="button" className="cel-bt alto" onClick={() => void lista.refetch()}>
              Tentar novamente
            </Button>
          </>
        ) : (
          <>
            <ErroApoio consultas={[[situacoes, OQUE.situacoes], [centros, OQUE.centros], [lojas, OQUE.lojas]]} />
            {!selecao.ativa && itens.length > 0 && (
              <TotalDaLista
                rotulo={`Total de ${contagem(itens.length, "compra", "compras")}`}
                valor={algumOculto ? "Valores ocultos" : brl(soma)}
              />
            )}
            <ListaCelular
              consulta={lista}
              oque="as compras"
              rotulo={cfg.titulo}
              itens={itens}
              chave={(c) => c.id}
              linha={linha}
              marca={(c) => `${selecao.ativa}:${selecao.marcados.has(c.id)}`}
              grupos={porData(
                (c: Resumo) => c.data_emissao.slice(0, 10),
                algumOculto ? undefined : (c) => c.total,
              )}
              vazio={vazio}
            />
          </>
        )}

        <FolhaDeAcoes aberta={folha === "mais"} onFechar={() => setFolha((x) => (x === "mais" ? "" : x))} acoes={acoesMais} />
        {folha === "filtros" && (
          <ComprasFiltroCelular
            rota={rota}
            atrasadas={atrasadas}
            estado={estado}
            onFechar={() => setFolha("")}
            aoAplicar={(e) => {
              muda(e);
              setFolha("");
            }}
          />
        )}
        {sugerindo !== undefined && (
          <Suspense fallback={null}>
            <SugestaoCompraModal open={sugerindo} onClose={() => setSugerindo(false)} />
          </Suspense>
        )}
        {acoes.node}
        {acoes.gerenteNode}
        {exportacao.node}
      </Tela>
    </div>
  );
}

function DetalhesCompra({ c }: { c: Resumo }) {
  return (
    <>
      <span className="cmp-l">
        {[
          `Compra nº\u00a0${c.numero}`,
          c.nfe_numero && `NF-e\u00a0${c.nfe_numero}`,
        ]
          .filter(Boolean)
          .join(" · ")}
      </span>
      {c.fornecedor_fantasia && c.fornecedor_fantasia !== c.fornecedor_nome && <span className="cmp-l">{c.fornecedor_fantasia}</span>}
      {c.prevista_em && (
        <span className="cmp-l">
          Entrega {dataBRd(c.prevista_em)}
          {c.confirmado_em ? " · confirmada" : ""}
        </span>
      )}
      {c.atrasada && (
        <span className="cmp-l-perigo" data-testid="compra-atrasada">
          atrasada {c.dias_atraso} {c.dias_atraso === 1 ? "dia" : "dias"}
        </span>
      )}
    </>
  );
}
