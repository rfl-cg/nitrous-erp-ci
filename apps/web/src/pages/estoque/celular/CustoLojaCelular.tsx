// Custo por loja no celular (CEL-12): respeita `relatorios.custos.ver`, exibe «Sem custo» quando ausente (nunca NaN),
// resumo por loja, busca, filtro «Apenas com divergência» e categoria, e folha com histórico + curva 90 dias + «Reavaliar custo».
import { DotsThreeVertical, Funnel, MagnifyingGlass, Scales } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useId } from "react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl } from "../../../lib/format";
import { OQUE } from "../../../lib/nomes-apoio";
import { brlCusto, comUnidade, parseNum, qtd } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { api, useCan } from "../../../lib/session";
import { useListaPaginada } from "../../../lib/useListaPaginada";
import { Folha, FolhaDeAcoes, FolhaDeFiltros, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { BuscaCelular, ListaCelular } from "../../../ui/celular/ListaCelular";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { Microfone } from "../../../ui/Microfone";
import { Button, Empty } from "../../../ui/ui";
import { nomeGrupo, useGrupos } from "../../itens/comum";
import { CustoProdutoPainel, pctTxt, useFiltrosDeCusto } from "../CustoLoja";
import { EstadoSemConexao } from "./comum-celular";
import "./estoque-celular.css";

function custoSeguro(v?: string | null): string {
  if (!v || !Number.isFinite(parseNum(v))) return "Sem custo";
  return brlCusto(v);
}

export default function CustoLojaCelular() {
  const can = useCan();
  const nav = useNavigate();
  const grupos = useGrupos();
  const { busca, setBusca, q, soDif, setSoDif, grupoId, setGrupoId, consulta } = useFiltrosDeCusto();
  const [filtrosAbertos, setFiltrosAbertos] = useEstadoDaTela("custos:filtros-abertos", false);
  const [maisAberto, setMaisAberto] = useEstadoDaTela("custos:mais-acoes", false);
  const [aberto, setAberto] = useEstadoDaTela<{ id: string; nome: string } | null>("custos:produto", null);
  const idGrupo = useId();

  const temPerm = can("relatorios.custos.ver");
  const lista = useListaPaginada(
    ["custos-estoque-cel", q, soDif, grupoId],
    (page, per_page) =>
      api.call(
        api.client.GET("/custos-estoque", {
          params: { query: { ...consulta, page, per_page } },
        }),
      ),
    { enabled: temPerm },
  );

  if (!temPerm) {
    return (
      <div className="est-cel">
        <Tela nome="estoque-custos" topo={<Topo titulo="Custo por loja" aoVoltar={() => window.history.back()} />}>
          <Empty title="Sem permissão para ver custos" text="Solicite ao administrador a permissão «Ver custo, lucro e margem nos relatórios»." />
        </Tela>
      </div>
    );
  }

  const d = lista.data;
  const itens = d?.items ?? [];
  const filtrando = !!(q || soDif || grupoId);
  const semRede = !d && (lista.isPaused || (lista.isError && ehErroDeRede(lista.error)));

  const acoesMais: AcaoDaFolha[] = [
    { rotulo: "Filtrar categoria", icone: Funnel, aoTocar: () => setFiltrosAbertos(true) },
    ...(can("relatorios.estoque.ver")
      ? [{ rotulo: "Valor do estoque", icone: Scales, aoTocar: () => void nav({ to: "/relatorios/estoque" }) }]
      : []),
  ];

  return (
    <div className="est-cel">
      <Tela
        nome="estoque-custos"
        topo={
          <Topo
            titulo="Custo por loja"
            aoVoltar={() => window.history.back()}
            acoes={[{ rotulo: "Mais ações", icone: DotsThreeVertical, abre: "dialog", aoTocar: () => setMaisAberto(true) }]}
          />
        }
      >
        <ErroApoio consultas={[[grupos, OQUE.grupos]]} />

        {d && (d.resumo.conferidos > 0 || filtrando) && (
          <div className="est-kpis" data-testid="resumo-custos">
            {d.resumo.valor_por_loja.map((v) => (
              <div className="est-kpi" key={v.loja_id}>
                <span>Valor do estoque ({v.nome})</span>
                <strong>{brl(v.valor)}</strong>
              </div>
            ))}
            <div className="est-kpi">
              <span>Produtos com custo diferente</span>
              <strong>{d.resumo.com_diferenca}</strong>
              <small>de {d.resumo.conferidos} conferidos</small>
            </div>
            <div className="est-kpi">
              <span>Reavaliações (30 dias)</span>
              <strong>{d.resumo.reavaliacoes_30_dias}</strong>
            </div>
          </div>
        )}

        <BuscaCelular rotulo="Buscar produto" valor={busca} aoMudar={setBusca} aoFiltrar={() => setFiltrosAbertos(true)} filtrosAtivos={grupoId ? 1 : 0} ditado={<Microfone aoTexto={setBusca} />} />

        <div className="est-pilulas" role="group" aria-label="Filtro de divergência">
          <button type="button" className={`chip ${!soDif ? "on" : ""}`} aria-pressed={!soDif} onClick={() => setSoDif(false)}>
            Todos
          </button>
          <button type="button" className={`chip ${soDif ? "on" : ""}`} aria-pressed={soDif} onClick={() => setSoDif(!soDif)} data-testid="so-diferenca">
            Apenas com divergência
          </button>
        </div>

        {semRede ? (
          <EstadoSemConexao aoTentar={() => void lista.refetch()} />
        ) : (
          <ListaCelular
            consulta={lista}
            oque="os custos por loja"
            rotulo="Custo por loja"
            itens={itens}
            chave={(p) => p.item_id}
            paginacao={lista}
            classeDaLista="lp-lista"
            vazio={
              filtrando ? (
                <Empty icon={<MagnifyingGlass className="ic" />} title="Nenhum produto nesse recorte" text="Limpe os filtros para ver todos os produtos." />
              ) : (
                <Empty icon={<Scales className="ic" />} title="Ainda sem custos por loja" text="O custo médio por loja começa na primeira compra depois da ativação." />
              )
            }
            linha={(p) => {
              const a = p.lojas[0];
              const pct = p.diferenca_pct ? pctTxt(p.diferenca_pct).txt : "";
              const nomesLoja = new Map((d?.lojas ?? []).map((l) => [l.id, l.nome]));
              return (
                <li className="lp" data-testid="custo-produto">
                  <button type="button" className="est-linha-bt" onClick={() => setAberto({ id: p.item_id, nome: p.nome })}>
                    <LinhaProduto
                      como="div"
                      foto={p.foto_id}
                      nome={p.nome}
                      secundaria={juntar(p.codigo, pct && `Diferença: ${pct}`)}
                      colunas={[
                        ...p.lojas.map((c) => ({
                          titulo: nomesLoja.get(c.loja_id) ?? "Loja",
                          valor: custoSeguro(c.custo),
                          testid: `custo-${c.loja_id}`,
                        })),
                        // o servidor põe a loja em uso primeiro
                        a ? { titulo: `Saldo ${d?.lojas[0]?.nome ?? ""}`.trim(), valor: comUnidade(qtd(a.saldo), p.unidade) } : false,
                        a ? { titulo: `Valor em estoque (${d?.lojas[0]?.nome ?? ""})`, valor: brl(a.valor) } : false,
                      ]}
                    />
                  </button>
                </li>
              );
            }}
          />
        )}
      </Tela>

      <FolhaDeAcoes aberta={maisAberto} onFechar={() => setMaisAberto(false)} acoes={acoesMais} />

      <FolhaDeFiltros
        aberta={filtrosAbertos}
        titulo="Filtrar custos por loja"
        onFechar={() => setFiltrosAbertos(false)}
        onLimpar={() => {
          setBusca("");
          setSoDif(false);
          setGrupoId("");
        }}
        onAplicar={() => setFiltrosAbertos(false)}
        rotuloAplicar="Aplicar filtros"
      >
        <div className="est-campo">
          <label htmlFor={idGrupo}>Categoria</label>
          <select id={idGrupo} value={grupoId} onChange={(e) => setGrupoId(e.target.value)}>
            <option value="">Todas as categorias</option>
            {(grupos.data ?? []).map((g) => (
              <option key={g.id} value={g.id}>
                {nomeGrupo(g)}
              </option>
            ))}
          </select>
        </div>
      </FolhaDeFiltros>

      <Folha
        aberta={!!aberto}
        titulo={aberto?.nome ?? "Histórico de custo"}
        onFechar={() => setAberto(null)}
        testid="folha-custo-produto"
        rodape={
          aberto && (
            <Button
              className="cel-bt alto largo"
              onClick={() => {
                const id = aberto.id;
                setAberto(null);
                void nav({ to: "/itens/produtos/$id", params: { id }, search: { aba: "custo" } as never });
              }}
            >
              Abrir ficha do produto
            </Button>
          )
        }
      >
        {aberto && <CustoProdutoPainel itemId={aberto.id} />}
      </Folha>
    </div>
  );
}
