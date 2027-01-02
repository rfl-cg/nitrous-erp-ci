// Lista de espera no celular (CEL-12): filtros em folha (produto, cliente, vendedor, situação), pílulas de situação,
// itens em LinhaProduto e ações WhatsApp, Registrar aviso e Cancelar com trava.
import { BellRinging, ChatCircleText, Check, Funnel } from "@phosphor-icons/react";
import { useId } from "react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { dataHoraBR } from "../../../lib/format";
import { buscarClientesCadastro } from "../../../lib/listas-apoio";
import { qtd } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { api } from "../../../lib/session";
import { useListaPaginada } from "../../../lib/useListaPaginada";
import { FolhaDeFiltros } from "../../../ui/celular/Folha";
import { ListaCelular } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { BuscaCampo } from "../../../ui/BuscaCampo";
import { CampoEscolhido } from "../../../ui/CampoEscolhido";
import { CelulaProduto, juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { Button, Empty } from "../../../ui/ui";
import { EstadoSemConexao } from "./comum-celular";
import { STATUS_ESPERA, useListaEsperaRegras, whatsDaEspera, type SituacaoEspera } from "../esperaRegras";
import "./estoque-celular.css";

export default function ListaEsperaCelular() {
  const { produto, setProduto, cliente, setCliente, minhas, setMinhas, status, setStatus, filtros, ocupado, pode, agir, confirmNode } = useListaEsperaRegras(true);
  const [filtrosAbertos, setFiltrosAbertos] = useEstadoDaTela("espera:filtros-abertos", false);
  const idVend = useId();
  const idSit = useId();

  const lista = useListaPaginada(["lista-espera-cel", filtros], (page, per_page) =>
    api.call(api.client.GET("/lista-espera", { params: { query: { ...filtros, page, per_page } } })),
  );

  const itens = lista.data?.items ?? [];
  const semRede = !lista.data && (lista.isPaused || (lista.isError && ehErroDeRede(lista.error)));
  const filtrosAtivos = (produto ? 1 : 0) + (cliente ? 1 : 0) + (minhas ? 1 : 0);

  return (
    <div className="est-cel">
      {confirmNode}
      <Tela
        nome="estoque-lista-espera"
        topo={
          <Topo
            titulo="Lista de espera"
            subtitulo={filtrosAtivos ? `${filtrosAtivos} ${filtrosAtivos === 1 ? "filtro ativo" : "filtros ativos"}` : undefined}
            aoVoltar={() => window.history.back()}
            acoes={[{ rotulo: "Filtrar lista de espera", icone: Funnel, aoTocar: () => setFiltrosAbertos(true) }]}
          />
        }
      >
        <div className="est-pilulas">
          <Pilulas
            rotulo="Situação"
            valor={status}
            aoEscolher={(v) => setStatus(v as SituacaoEspera)}
            opcoes={[
              { valor: "", rotulo: "Todas" },
              { valor: "aberta", rotulo: "Aguardando" },
              { valor: "avisada", rotulo: "Aviso pendente" },
              { valor: "atendida", rotulo: "Avisada" },
              { valor: "cancelada", rotulo: "Cancelada" },
            ]}
          />
        </div>

        {semRede ? (
          <EstadoSemConexao aoTentar={() => void lista.refetch()} />
        ) : (
          <ListaCelular
            consulta={lista}
            oque="a lista de espera"
            rotulo="Lista de espera"
            itens={itens}
            chave={(e) => e.id}
            paginacao={lista}
            classeDaLista="lp-lista"
            vazio={
              <Empty
                icon={<BellRinging className="ic" />}
                title="Nenhum cliente na lista de espera"
                text="Na ficha do produto ou na linha de um pedido sem saldo, use «Avisar na chegada do produto» para registrar o cliente."
              />
            }
            linha={(e) => (
              <LinhaProduto
                foto={e.foto_id}
                nome={e.item_nome}
                secundaria={juntar(e.cliente_nome, e.loja_nome, e.vendedor_nome, dataHoraBR(e.criada_em), e.observacao)}
                data-testid="espera-linha"
                colunas={[
                  // quantidade-br:ok só exibição em ColunaProduto (não é campo editável)
                  { titulo: "Quantidade", valor: qtd(e.quantidade) },
                  // quantidade-br:ok só exibição em ColunaProduto (não é campo editável)
                  { titulo: "Saldo", valor: qtd(e.saldo) },
                ]}
              >
                <div className="est-selos">
                  <span className={`status ${STATUS_ESPERA[e.status]?.c ?? "s-draft"}`}>{STATUS_ESPERA[e.status]?.l ?? e.status}</span>
                </div>
                <div className="est-acoes-inline">
                  {e.status === "avisada" && e.cliente_fone && (
                    <a className="btn cel-bt" href={whatsDaEspera(e)} target="_blank" rel="noopener noreferrer" data-testid="espera-whats">
                      <ChatCircleText className="ic" />
                      WhatsApp
                    </a>
                  )}
                  {pode && e.status === "avisada" && (
                    <Button className="cel-bt primary" disabled={!!ocupado} onClick={() => void agir(e, "avisei")} data-testid="espera-avisei">
                      <Check className="ic" />
                      Registrar aviso
                    </Button>
                  )}
                  {pode && (e.status === "aberta" || e.status === "avisada") && (
                    <Button className="cel-bt" disabled={!!ocupado} onClick={() => void agir(e, "cancelar")} data-testid="espera-cancelar">
                      Cancelar espera
                    </Button>
                  )}
                </div>
              </LinhaProduto>
            )}
          />
        )}
      </Tela>

      <FolhaDeFiltros
        aberta={filtrosAbertos}
        titulo="Filtrar lista de espera"
        onFechar={() => setFiltrosAbertos(false)}
        onLimpar={() => {
          setProduto(null);
          setCliente(null);
          setMinhas(false);
          setStatus("");
        }}
        onAplicar={() => setFiltrosAbertos(false)}
        rotuloAplicar="Aplicar filtros"
      >
        <div className="est-filtros" data-testid="espera-filtros">
          <div className="est-grupo">
            <span className="est-rotulo">Produto</span>
            {produto ? (
              <CampoEscolhido className="espera-cli" nome={produto.nome} campo="Produto" testid="espera-filtro-produto" rotulo="Limpar produto" onLimpar={() => setProduto(null)} />
            ) : (
              <BuscaCampo
                label="Produto"
                placeholder="Buscar produto"
                buscar={(t) => api.call(api.client.GET("/produtos", { params: { query: { q: t, per_page: 8 } } })).then((r) => r.items)}
                render={(p) => <CelulaProduto foto={p.foto_id}>{p.nome}</CelulaProduto>}
                onPick={(p) => setProduto({ id: p.id, nome: p.nome })}
              />
            )}
          </div>
          <div className="est-grupo">
            <span className="est-rotulo">Cliente</span>
            {cliente ? (
              <CampoEscolhido className="espera-cli" nome={cliente.nome} campo="Cliente" testid="espera-filtro-cliente" rotulo="Limpar cliente" onLimpar={() => setCliente(null)} />
            ) : (
              <BuscaCampo label="Cliente" placeholder="Buscar cliente" buscar={buscarClientesCadastro} render={(p) => p.nome} onPick={(p) => setCliente({ id: p.id, nome: p.nome })} />
            )}
          </div>
          <div className="est-campo">
            <label htmlFor={idVend}>Vendedor</label>
            <select id={idVend} value={minhas ? "minhas" : ""} onChange={(e) => setMinhas(e.target.value === "minhas")} data-testid="espera-filtro-vendedor">
              <option value="">Todos</option>
              <option value="minhas">Só as minhas</option>
            </select>
          </div>
          <div className="est-campo">
            <label htmlFor={idSit}>Situação</label>
            <select id={idSit} value={status} onChange={(e) => setStatus(e.target.value as SituacaoEspera)} data-testid="espera-filtro-status">
              <option value="">Todas</option>
              {Object.entries(STATUS_ESPERA).map(([v, s]) => (
                <option key={v} value={v}>
                  {s.l}
                </option>
              ))}
            </select>
          </div>
        </div>
      </FolhaDeFiltros>
    </div>
  );
}
