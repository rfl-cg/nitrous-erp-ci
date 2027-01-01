import { RodapePaginacao } from "../../ui/Paginacao";
import { BellRinging, ChatCircleText, Check } from "@phosphor-icons/react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { lazy } from "react";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { dataHoraBR } from "../../lib/format";
import { api } from "../../lib/session";
import { useEstadoDaTela, VistaPorModo } from "../../lib/estado-da-tela";
import { buscarClientesCadastro } from "../../lib/listas-apoio";
import { BuscaCampo } from "../../ui/BuscaCampo";
import { CampoEscolhido } from "../../ui/CampoEscolhido";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Empty, Field, ThAcoes } from "../../ui/ui";
import { CelulaProduto } from "../../ui/LinhaProduto";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar } from "../../ui/ErroCarregar";
import { EstoqueTabs } from "./comum";
import { qtd } from "../../lib/numeros";
import { STATUS_ESPERA, useListaEsperaRegras, whatsDaEspera, type SituacaoEspera } from "./esperaRegras";
import "./espera.css";

// Estoque › Lista de espera (EST-08): clientes que querem um produto sem saldo. Quando o saldo da loja cobre a quantidade, a espera vira «avisada»
// e o vendedor recebe a tarefa na Agenda e o aviso no sino. Nada é enviado ao cliente: o vendedor liga ou abre o WhatsApp daqui.

type Escolha = { id: string; nome: string };

function FiltroBusca<T extends { id: string; nome: string }>({ rotulo, escolhido, onChange, buscar, render, testid }: { rotulo: string; escolhido: Escolha | null; onChange: (e: Escolha | null) => void; buscar: (q: string) => Promise<T[]>; render: (p: T) => React.ReactNode; testid: string }) {
  return (
    <Field como="div" label={rotulo}>
      {escolhido ? (
        <CampoEscolhido className="espera-cli" nome={escolhido.nome} campo={rotulo} testid={testid} rotulo={`Limpar ${rotulo.toLowerCase()}`} onLimpar={() => onChange(null)} />
      ) : (
        <BuscaCampo label={rotulo} placeholder="Buscar" buscar={buscar} render={render} onPick={(p) => onChange({ id: p.id, nome: p.nome })} />
      )}
    </Field>
  );
}

const ListaEsperaCelular = lazy(() => import("./celular/ListaEsperaCelular"));

export function ListaEspera() {
  return <VistaPorModo celular={<ListaEsperaCelular />} mesa={<ListaEsperaDeMesa />} />;
}

function ListaEsperaDeMesa() {
  const registrosPorPagina = useRegistrosPorPagina();
  const { produto, setProduto, cliente, setCliente, minhas, setMinhas, status, setStatus, filtros, ocupado, pode, agir, confirmNode } = useListaEsperaRegras(false);
  const [page, setPage] = useEstadoDaTela("espera:pagina", 1);
  const q = useQuery({
    queryKey: ["lista-espera", filtros, page, registrosPorPagina],
    queryFn: () => api.call(api.client.GET("/lista-espera", { params: { query: { ...filtros, page, per_page: registrosPorPagina } } })),
    placeholderData: keepPreviousData,
  });
  const itens = q.data?.items ?? [];
  const total = q.data?.total ?? 0;
  const filtrar = <T,>(f: (v: T) => void) => (v: T) => (f(v), setPage(1));

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Estoque</div>
          <h1>Lista de espera</h1>
          <div className="sub">Clientes aguardando um produto sem saldo. No recebimento, o vendedor recebe a tarefa na Agenda e o aviso no sino.</div>
        </div>
      </div>
      <EstoqueTabs />
      <div className="espera-filtros reveal" data-testid="espera-filtros">
        <FiltroBusca rotulo="Produto" testid="espera-filtro-produto" escolhido={produto} onChange={filtrar(setProduto)} buscar={(t) => api.call(api.client.GET("/produtos", { params: { query: { q: t, per_page: 8 } } })).then((r) => r.items)} render={(p) => <CelulaProduto foto={p.foto_id}>{p.nome}</CelulaProduto>} />
        <FiltroBusca rotulo="Cliente" testid="espera-filtro-cliente" escolhido={cliente} onChange={filtrar(setCliente)} buscar={buscarClientesCadastro} render={(p) => p.nome} />
        <Field label="Vendedor">
          <select value={minhas ? "minhas" : ""} onChange={(e) => (setMinhas(e.target.value === "minhas"), setPage(1))} aria-label="Vendedor" data-testid="espera-filtro-vendedor">
            <option value="">Todos</option>
            <option value="minhas">Só as minhas</option>
          </select>
        </Field>
        <Field label="Situação">
          <select value={status} onChange={(e) => (setStatus(e.target.value as SituacaoEspera), setPage(1))} aria-label="Situação" data-testid="espera-filtro-status">
            <option value="">Todas</option>
            {Object.entries(STATUS_ESPERA).map(([v, s]) => <option key={v} value={v}>{s.l}</option>)}
          </select>
        </Field>
      </div>
      <AvisoAtualizar q={q} />
      <CorpoDaLista
        q={q}
        oque="a lista de espera"
        vazio={total === 0 ? <Empty icon={<BellRinging className="ic" />} title="Nenhum cliente na lista de espera" text="Na ficha do produto ou na linha de um pedido sem saldo, use «Avisar na chegada do produto» para registrar o cliente." /> : null}
      >
        <TabelaResponsiva rotulo="Lista de espera"
          className="table-wrap reveal"
          colunas={[{ id: "c", label: "Cliente", prioridade: 1, principal: true }, { id: "p", label: "Produto", prioridade: 1 }, { id: "l", label: "Loja", prioridade: 3 }, { id: "q", label: "Quantidade", prioridade: 2 }, { id: "s", label: "Saldo", prioridade: 2 }, { id: "v", label: "Vendedor", prioridade: 3 }, { id: "d", label: "Registrada em", prioridade: 3 }, { id: "st", label: "Situação", prioridade: 1 }, { id: "a", label: "Ações", prioridade: 1, papel: "acoes" }]}
        >
          <table data-testid="espera-tabela">
            <thead>
              <tr>
                <th>Cliente</th>
                <th>Produto</th>
                <th>Loja</th>
                <th className="r">Quantidade</th>
                <th className="r">Saldo</th>
                <th>Vendedor</th>
                <th>Registrada em</th>
                <th>Situação</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {itens.map((e, k) => (
                <tr key={e.id} style={{ ["--i" as string]: k }} data-testid="espera-linha">
                  <td>
                    <b>{e.cliente_nome}</b>
                    {e.observacao && <small className="muted espera-obs"> · {e.observacao}</small>}
                  </td>
                  <td><CelulaProduto foto={e.foto_id}>{e.item_nome}</CelulaProduto></td>
                  <td>{e.loja_nome}</td>
                  <td className="r num">{qtd(e.quantidade)}</td>
                  <td className="r num">{qtd(e.saldo)}</td>
                  <td>{e.vendedor_nome}</td>
                  <td>{dataHoraBR(e.criada_em)}</td>
                  <td><span className={`status ${STATUS_ESPERA[e.status]!.c}`}>{STATUS_ESPERA[e.status]!.l}</span></td>
                  <td className="espera-ac">
                    {e.status === "avisada" && e.cliente_fone && (
                      <a className="btn sm" href={whatsDaEspera(e)} target="_blank" rel="noopener noreferrer" data-testid="espera-whats"><ChatCircleText className="ic" />WhatsApp</a>
                    )}
                    {pode && e.status === "avisada" && (
                      <button className="btn sm primary" disabled={!!ocupado} onClick={() => void agir(e, "avisei")} data-testid="espera-avisei"><Check className="ic" />Registrar aviso</button>
                    )}
                    {pode && (e.status === "aberta" || e.status === "avisada") && (
                      <button className="btn sm ghost" disabled={!!ocupado} onClick={() => void agir(e, "cancelar")} data-testid="espera-cancelar">Cancelar</button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      </CorpoDaLista>
      <RodapePaginacao pagina={page} total={total} tamanho={registrosPorPagina} paginar={setPage} nome="registros" esconder="tudo" />
      {confirmNode}
    </>
  );
}
