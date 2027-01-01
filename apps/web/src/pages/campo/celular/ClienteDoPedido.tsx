// «Cliente do pedido» no celular (CEL-05): a carteira em ordem de agenda, a busca no servidor (ou no aparelho) e o cadastro
// rápido. Um toque escolhe; o cliente com atraso abre a ficha antes. A consulta é a da escolha de sempre (`consultarClientes`).
import { MagnifyingGlass, UserPlus } from "@phosphor-icons/react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { useDebouncedValor } from "../../../lib/debounce";
import { iniciais } from "../../../lib/format";
import { escopoDe, type Escopo as Dono } from "../../../lib/offline/armazem";
import { useRede } from "../../../lib/offline/rede";
import { useMe } from "../../../lib/session";
import { fonteLocal } from "../../../ui/celular/az";
import { Folha } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { ListaAZ } from "../../../ui/celular/ListaAZ";
import { ErroOpcoes } from "../../../ui/ErroCarregar";
import { ComMicrofone } from "../../../ui/Microfone";
import { Spinner } from "../../../ui/ui";
import { CadastroRapidoCliente } from "../CadastroRapidoCliente";
import { consultarClientes } from "../clientes-local";
import { docDe, lembrarRecente, lerRecentes, pedidosHojeFalharam, POR_PAGINA, rotuloPedidosHoje, termoBusca, usePedidosHoje, type ClienteCampo } from "../cliente";
import { FichaDoCliente } from "../EscolherCliente";
import "../cliente-campo.css";

type Escopo = "carteira" | "todos";

/** A carteira inteira, em páginas de 500 (até 5.000), para a ordem de agenda e o índice de letras. */
async function carteiraInteira(dono: Dono, vendedor_id: string): Promise<ClienteCampo[]> {
  const todos: ClienteCampo[] = [];
  for (let page = 1; page <= 10; page++) {
    const r = await consultarClientes(dono, { termo: "", vendedor_id, page, per_page: 500 });
    todos.push(...r.items);
    if (!r.items.length || todos.length >= r.total) break;
  }
  return todos;
}

export function ClienteDoPedido({ selecionadoId, onEscolher }: { selecionadoId?: string; onEscolher: (c: ClienteCampo) => void }) {
  const { data: me } = useMe();
  const funcionarioId = me?.funcionario_id;
  const dono = me ? escopoDe(me) : undefined;
  const online = useRede().online;
  const [q, setQ] = useState("");
  const termo = termoBusca(useDebouncedValor(q, 220));
  const [escolhido, setEscopo] = useState<Escopo | null>(null);
  const [aviso, setAviso] = useState<ClienteCampo | null>(null);
  const [cadastrando, setCadastrando] = useState(false);
  const pedidosHoje = usePedidosHoje(online);
  // lido a cada desenho: a etapa fica montada, e quem foi escolhido tem de aparecer ao voltar
  const recentes = lerRecentes(funcionarioId);

  const carteira = useQuery({
    queryKey: ["clientes", "campo", "agenda", funcionarioId],
    enabled: !!dono && !!funcionarioId,
    networkMode: "always",
    queryFn: () => carteiraInteira(dono!, funcionarioId!),
  });
  const buscando = termo !== "";
  // A mesma regra da escolha na tela grande: a busca sem resultado na carteira passa sozinha para «Todos» (sem conexão, é o que
  // permite achar o cliente de fora da carteira).
  // erro-silencioso: só a contagem que decide o filtro; a falha da busca é avisada pela própria lista
  const nBusca = useQuery({
    queryKey: ["clientes", "campo", "n", "carteira", funcionarioId, termo],
    enabled: buscando && !!dono && !!funcionarioId,
    networkMode: "always",
    queryFn: () => consultarClientes(dono!, { termo, vendedor_id: funcionarioId, page: 1, per_page: 1 }).then((r) => r.total),
  });
  const nCarteira = buscando ? nBusca.data : carteira.data?.length;
  const temCarteira = (nCarteira ?? 0) > 0;
  const escopo: Escopo = escolhido ?? (funcionarioId && (temCarteira || (buscando ? nBusca.isPending : carteira.isPending)) ? "carteira" : "todos");
  const emAgenda = !buscando && escopo === "carteira";

  const lista = useInfiniteQuery({
    queryKey: ["clientes", "campo", "lista", escopo, funcionarioId, termo],
    enabled: !!dono && !emAgenda && (escopo === "todos" || !!funcionarioId),
    networkMode: "always",
    initialPageParam: 1,
    queryFn: ({ pageParam }) => consultarClientes(dono!, { termo, vendedor_id: escopo === "carteira" ? funcionarioId : undefined, page: pageParam }),
    getNextPageParam: (ultima, todas) => (todas.length * POR_PAGINA < ultima.total ? todas.length + 1 : undefined),
  });
  const itens = (lista.data?.pages ?? []).flatMap((p) => p.items);
  const total = lista.data?.pages[0]?.total ?? 0;
  // erro-silencioso: só a contagem da pílula «Todos»; a falha da lista é avisada pela própria lista
  const nTodos = useQuery({
    queryKey: ["clientes", "campo", "n", "todos", funcionarioId, ""],
    enabled: !!dono,
    networkMode: "always",
    queryFn: () => consultarClientes(dono!, { termo: "", page: 1, per_page: 1 }).then((r) => r.total),
  });
  const fonte = useMemo(() => fonteLocal(carteira.data ?? [], (c) => c.nome), [carteira.data]);

  const confirmar = (c: ClienteCampo) => {
    lembrarRecente(funcionarioId, c);
    setAviso(null);
    // como a escolha da tela grande a cada abertura: ao voltar à etapa, a busca e o filtro começam limpos (e os recentes à vista)
    setQ("");
    setEscopo(null);
    onEscolher(c);
  };
  const tocar = (c: ClienteCampo) => (c.situacao === "atrasado" ? setAviso(c) : confirmar(c));
  const marca = (c: ClienteCampo) => `${c.id === selecionadoId}|${pedidosHoje.data?.[c.id]?.n ?? 0}`;
  const linha = (c: ClienteCampo) => {
    const hoje = pedidosHoje.data?.[c.id];
    const situacao = c.situacao === "atrasado" ? ({ texto: "Atrasado", tom: "perigo" } as const)
      : c.provisorio ? ({ texto: "Novo · sincroniza", tom: "aviso" } as const)
      : hoje ? ({ texto: rotuloPedidosHoje(hoje.n), tom: "info" } as const)
      : c.id === selecionadoId ? ({ texto: "Selecionado", tom: "sucesso" } as const)
      : undefined;
    return (
      <Linha
        key={c.id}
        testid="campo-cliente-linha"
        inicio={<span className="cc-av" aria-hidden>{iniciais(c.nome)}</span>}
        titulo={c.nome}
        secundaria={[docDe(c), [c.cidade, c.uf].filter(Boolean).join("/")].filter(Boolean).join(" · ")}
        situacao={situacao}
        seta={!situacao}
        aoTocar={() => tocar(c)}
      />
    );
  };

  return (
    <div className="campo-cli cc-cliente">
      <label className="cc-busca">
        <MagnifyingGlass className="ic" aria-hidden />
        <ComMicrofone aoTexto={setQ}>
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Nome, telefone ou CNPJ" aria-label="Buscar cliente por nome, CNPJ ou telefone" inputMode="search" enterKeyHint="search" autoComplete="off" />
        </ComMicrofone>
      </label>
      <button type="button" className="btn" data-testid="campo-cliente-novo" onClick={() => setCadastrando(true)}>
        <UserPlus className="ic" /> Cadastrar novo cliente
      </button>

      {funcionarioId && (temCarteira || escopo === "carteira") && (
        <div className="cc-seg" role="group" aria-label="Filtro de clientes">
          <button type="button" aria-pressed={escopo === "carteira"} onClick={() => setEscopo("carteira")}>Minha carteira · {nCarteira ?? "…"}</button>
          <button type="button" aria-pressed={escopo === "todos"} onClick={() => setEscopo("todos")}>Todos · {nTodos.data ?? "…"}</button>
        </div>
      )}

      {!buscando && recentes.length > 0 && (
        <section aria-label="Recentes">
          <h2 className="cc-lab">Recentes</h2>
          <div className="cc-rec">
            {recentes.map((c) => (
              <button type="button" key={c.id} className="cc-chip" aria-pressed={selecionadoId === c.id} onClick={() => tocar(c)}>
                <span className="cc-av" aria-hidden>{iniciais(c.nome)}</span>
                <span className="cc-chip-n">{c.nome}</span>
              </button>
            ))}
          </div>
        </section>
      )}

      {!online && <p role="status" className="cc-msg" data-testid="campo-cliente-offline">Sem conexão: exibindo os clientes salvos neste aparelho.</p>}
      {pedidosHojeFalharam(pedidosHoje) && <ErroOpcoes q={pedidosHoje} oque="os pedidos de hoje dos clientes" />}

      {emAgenda ? (
        <ListaAZ fonte={fonte} consulta={carteira} oque="os clientes" rotulo="Clientes" chave={(c) => c.id} linha={linha} marca={marca} vazio={<p role="status" className="cc-msg">Nenhum cliente na sua carteira.</p>} />
      ) : (
        <>
          <h2 className="cc-lab">{buscando ? "Resultados" : "Todos os clientes"}</h2>
          <ul className="cel-cartao" aria-label={buscando ? "Resultados" : "Todos os clientes"}>{itens.map(linha)}</ul>
          {lista.isPending && !lista.isError && <p role="status" className="cc-msg"><Spinner label="Buscando" /></p>}
          {lista.isError && <p role="status" className="cc-msg">Não foi possível buscar agora. Confira a conexão e tente novamente.</p>}
          {lista.isSuccess && itens.length === 0 && (
            <p role="status" className="cc-msg">
              {!online && buscando ? (
                "Nenhum cliente salvo no aparelho com essa busca. Sem conexão, é possível apenas buscar entre eles ou cadastrar um novo."
              ) : escopo === "carteira" && (nTodos.data ?? 0) > 0 ? (
                <>
                  Nenhum cliente na sua carteira com essa busca.{" "}
                  <button type="button" className="cc-link" onClick={() => setEscopo("todos")}>Buscar em todos os clientes</button>
                </>
              ) : (
                "Nenhum cliente encontrado. Cadastre um novo cliente."
              )}
            </p>
          )}
          {lista.hasNextPage && (
            <button type="button" className="btn cc-mais" onClick={() => lista.fetchNextPage()} disabled={lista.isFetchingNextPage}>
              {lista.isFetchingNextPage ? "Carregando…" : `Ver mais (${itens.length} de ${total})`}
            </button>
          )}
        </>
      )}

      <Folha
        aberta={!!aviso}
        titulo="Situação do cliente"
        onFechar={() => setAviso(null)}
        rodape={<button type="button" className="btn cel-bt primary alto" data-testid="campo-cliente-usar" onClick={() => aviso && confirmar(aviso)}>Usar este cliente</button>}
      >
        {aviso && <div className="campo-cli"><FichaDoCliente cliente={aviso} hoje={pedidosHoje.data?.[aviso.id]?.n} /></div>}
      </Folha>
      {cadastrando && (
        <CadastroRapidoCliente
          aoCadastrar={(c) => {
            setCadastrando(false);
            confirmar(c);
          }}
          aoFechar={() => setCadastrando(false)}
        />
      )}
    </div>
  );
}
