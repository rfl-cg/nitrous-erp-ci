// Lista de cotações no celular (CEL-10, moldes lista, filtro e seleção).
import type { Schemas } from "@nitrous/api-client";
import { ClipboardText, DotsThreeVertical, Export, ListChecks, Plus, Trash, X } from "@phosphor-icons/react";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useMemo, useState } from "react";
import { contagem, digits } from "../../../lib/format";
import { useLojas } from "../../../lib/listas-apoio";
import { memoriaDoDia } from "../../../lib/memoria-do-dia";
import { OQUE } from "../../../lib/nomes-apoio";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { api, useCan, useMe } from "../../../lib/session";
import { urlExportacao, type FormatoExportacao } from "../../../lib/urlExportacao";
import { useListaPaginada } from "../../../lib/useListaPaginada";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { SemConexao } from "../../../ui/celular/Estados";
import { FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular, porData } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, TopoSelecao } from "../../../ui/celular/Topo";
import { useSelecao } from "../../../ui/celular/useSelecao";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { Button } from "../../../ui/ui";
import { useExportacao } from "../../../ui/useExportacao";
import { dataBRd, VazioPeriodo } from "../comum";
import {
  estadoInicialCotacoes,
  filtrosAtivosCotacoes,
  filtrosDaListaCotacoes,
  SIT,
  useCotacoesExcluir,
  type BuscaCotacoesUrl,
  type EstadoListaCotacoes,
} from "../cotacoesRegras";
import { CotacoesFiltroCelular } from "./CotacoesFiltroCelular";
import "../estoque.css";
import "./compras-celular.css";

type Resumo = Schemas["CotacaoResumo"];

const memoria = memoriaDoDia<EstadoListaCotacoes>();

export default function CotacoesListaCelular() {
  const me = useMe().data;
  if (!me) return null;
  const chave = `${me.user_id}:${me.loja_atual.id}`;
  return <Lista key={chave} chave={chave} />;
}

function Lista({ chave }: { chave: string }) {
  const can = useCan();
  const nav = useNavigate();
  const lojas = useLojas();
  const exportacao = useExportacao();
  const buscaUrl = useSearch({ strict: false }) as BuscaCotacoesUrl;
  const lojaDoLink = useMe().data?.lojas.find((l) => l.id === buscaUrl.loja_id)?.nome;
  const temParamUrl = Boolean(buscaUrl.prazo || buscaUrl.loja_id || buscaUrl.sem_compra || buscaUrl.de || buscaUrl.ate || buscaUrl.numero || buscaUrl.respondido);

  const [estado, setEstado] = useState<EstadoListaCotacoes>(() => (temParamUrl ? estadoInicialCotacoes(buscaUrl) : (memoria.lembrar(chave) ?? estadoInicialCotacoes(buscaUrl))));
  useEffect(() => {
    memoria.guardar(chave, estado);
  }, [chave, estado]);
  const muda = (m: Partial<EstadoListaCotacoes>) => setEstado((e) => ({ ...e, ...m }));

  const { prazo, periodo, filtros } = filtrosDaListaCotacoes(estado, buscaUrl);
  const exportar = (formato: FormatoExportacao) => exportacao.baixar(urlExportacao("cotacoes", formato, null, filtros), { sucesso: "Arquivo exportado", falha: "Não foi possível exportar." });
  const q = useListaPaginada(
    ["cotacoes", periodo.de, periodo.ate, estado.resp, estado.forn?.id, estado.numero, prazo, estado.produto?.id, estado.loja, buscaUrl.loja_id, buscaUrl.sem_compra],
    (page, per_page) => api.call(api.client.GET("/cotacoes", { params: { query: { ...filtros, page, per_page } } })),
  );
  const itens = q.data?.items ?? [];
  const semRede = !q.data && (q.isPaused || (q.isError && ehErroDeRede(q.error)));
  const nunca = !q.isLoading && !q.isError && !q.data?.ultimo_em && !estado.resp && !estado.forn && !prazo && !estado.numero && !estado.produto && !estado.loja;

  const selecao = useSelecao();
  const marcados = useMemo(() => [...selecao.marcados], [selecao.marcados]);
  const { excluir, node } = useCotacoesExcluir(selecao.sair);
  const [folha, setFolha] = useState<"" | "mais" | "filtros">("");

  const podeCriar = can("estoque.cotacoes.criar");
  const podeSelecionar = can("estoque.cotacoes.excluir") && itens.length > 0;
  const ativos = filtrosAtivosCotacoes(estado, buscaUrl);

  const acoesMais: AcaoDaFolha[] = [
    ...(podeCriar ? [{ rotulo: "Nova cotação", icone: Plus, aoTocar: () => void nav({ to: "/estoque/cotacoes/nova" }) }] : []),
    ...(podeSelecionar ? [{ rotulo: "Selecionar", icone: ListChecks, aoTocar: () => selecao.entrar() }] : []),
    ...(can("estoque.cotacoes.exportar")
      ? [
          { rotulo: exportacao.baixando ? "Exportando CSV…" : "Exportar CSV", icone: Export, aoTocar: () => void exportar("csv") },
          { rotulo: exportacao.baixando ? "Exportando Excel…" : "Exportar Excel", icone: Export, aoTocar: () => void exportar("xlsx") },
        ]
      : []),
  ];

  const vazio = nunca ? (
    <div className="empty-card reveal">
      <div className="ico">
        <ClipboardText className="ic" />
      </div>
      <h3>Nenhuma cotação cadastrada</h3>
      <p>Solicite preços a vários fornecedores de uma só vez: cada um recebe um link por e-mail e informa os valores, para comparação antes da compra.</p>
      {podeCriar && (
        <div className="btns">
          <Link to="/estoque/cotacoes/nova" className="btn primary" data-testid="nova-cotacao">
            <Plus className="ic" />
            Nova cotação
          </Link>
        </div>
      )}
    </div>
  ) : (
    <VazioPeriodo
      periodo={periodo}
      ultimoEm={q.data?.ultimo_em}
      oque="cotação"
      artigo="a"
      onVer={(p) => muda({ escolhido: p })}
      icon={<ClipboardText className="ic" />}
    />
  );

  const n = marcados.length;
  const rotuloTodos = q.data && itens.length < q.data.total ? `Selecionar ${itens.length} de ${q.data.total}` : "Selecionar todas";

  const linha = (c: Resumo) => (
    <Linha
      testid="linha-cotacao"
      titulo={`Cotação nº\u00a0${c.numero}`}
      secundaria={
        <>
          {c.fornecedores && <span className="cmp-l">{c.fornecedores}</span>}
          <span className="cmp-l">
            {[
              c.prazo && `Prazo ${dataBRd(c.prazo)}`,
              `${c.respostas} de ${c.total_fornecedores} ${c.respostas === 1 ? "respondeu" : "responderam"}`,
            ]
              .filter(Boolean)
              .join(" · ")}
          </span>
        </>
      }
      situacao={{ texto: SIT[c.situacao].l, tom: SIT[c.situacao].tom }}
      href={`/estoque/cotacoes/${c.id}`}
      aoTocar={() => void nav({ to: "/estoque/cotacoes/$id", params: { id: c.id } })}
      selecao={selecao.daLinha(c.id)}
      aoSegurar={podeSelecionar ? () => selecao.entrar(c.id) : undefined}
    />
  );

  return (
    <div className="cmp-cel">
      <Tela
        nome="cotacoes"
        testid="lista-cotacoes-celular"
        topo={
          selecao.ativa ? (
            <TopoSelecao
              titulo={contagem(n, "cotação selecionada", "cotações selecionadas")}
              aoFechar={selecao.sair}
              aoSelecionarTodos={() => selecao.alternarTodos(itens.map((c) => c.id))}
              rotuloTodos={rotuloTodos}
            />
          ) : (
            <Topo
              titulo="Cotações"
              subtitulo={periodo.rotulo}
              aoTocarSubtitulo={() => setFolha("filtros")}
              acoes={acoesMais.length > 0 ? [{ rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setFolha("mais") }] : undefined}
            />
          )
        }
        rodape={
          selecao.ativa ? (
            <RodapeTarefa
              resumo={{ rotulo: "Selecionadas", valor: contagem(n, "cotação", "cotações") }}
              acao={{
                id: "excluir-cotacoes",
                rotulo: "Excluir selecionadas",
                icone: Trash,
                aoTocar: () => excluir(marcados),
                rotuloCarregando: "Excluindo…",
                falta: n ? undefined : { texto: "Selecione uma cotação", ir: () => undefined },
              }}
            />
          ) : undefined
        }
      >
        {!semRede && !selecao.ativa && !nunca && (
          <BuscaCelular
            rotulo="Número da cotação"
            valor={estado.numero}
            aoMudar={(v) => muda({ numero: digits(v) })}
            aoFiltrar={() => setFolha("filtros")}
            filtrosAtivos={ativos + (estado.resp ? 1 : 0)}
          />
        )}

        <div className="cmp-pilulas" hidden={semRede || selecao.ativa || nunca}>
          {buscaUrl.prazo && (
            <button
              type="button"
              className="cmp-atalho-pill"
              onClick={() => void nav({ to: "/estoque/cotacoes" })}
            >
              Prazo: {[dataBRd(buscaUrl.prazo), lojaDoLink, buscaUrl.sem_compra ? "sem compra gerada" : null].filter(Boolean).join(" · ")}
              <X className="ic" aria-hidden="true" />
            </button>
          )}
          <Pilulas
            rotulo="Respondido"
            opcoes={[
              { valor: "", rotulo: "Todas" },
              { valor: "sim", rotulo: "Todos responderam" },
              { valor: "nao", rotulo: "Resposta pendente" },
            ]}
            valor={estado.resp}
            aoEscolher={(resp) => muda({ resp })}
          />
        </div>

        {semRede ? (
          <>
            <SemConexao detalhe="A lista de cotações aparece quando a conexão voltar." />
            <Button type="button" className="cel-bt alto" onClick={() => void q.refetch()}>
              Tentar novamente
            </Button>
          </>
        ) : (
          <>
            <ErroApoio consultas={[[lojas, OQUE.lojas]]} />
            <ListaCelular
              consulta={q}
              oque="as cotações"
              rotulo="Cotações"
              itens={itens}
              chave={(c) => c.id}
              linha={linha}
              marca={(c) => `${selecao.ativa}:${selecao.marcados.has(c.id)}`}
              grupos={porData((c: Resumo) => c.data.slice(0, 10))}
              paginacao={q}
              vazio={vazio}
            />
          </>
        )}

        <FolhaDeAcoes aberta={folha === "mais"} onFechar={() => setFolha((x) => (x === "mais" ? "" : x))} acoes={acoesMais} />
        {folha === "filtros" && (
          <CotacoesFiltroCelular
            estado={estado}
            buscaUrl={buscaUrl}
            onFechar={() => setFolha("")}
            aoAplicar={(e) => {
              muda(e);
              setFolha("");
            }}
          />
        )}
        {node}
        {exportacao.node}
      </Tela>
    </div>
  );
}
