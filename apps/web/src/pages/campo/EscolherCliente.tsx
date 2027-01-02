import { MagnifyingGlass, UserPlus } from "@phosphor-icons/react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { useDebouncedValor } from "../../lib/debounce";
import { brl, iniciais, situacaoClass, situacaoLabel } from "../../lib/format";
import { escopoDe } from "../../lib/offline/armazem";
import { useRede } from "../../lib/offline/rede";
import { api, useMe } from "../../lib/session";
import { Sheet, Spinner } from "../../ui/ui";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { OCULTO, oculto } from "../../ui/Protegido";
import { CadastroRapidoCliente } from "./CadastroRapidoCliente";
import { consultarClientes } from "./clientes-local";
import {
  POR_PAGINA,
  creditoDoCadastro,
  docDe,
  lembrarRecente,
  lerRecentes,
  pedidosHojeFalharam,
  rotuloPedidosHoje,
  sobraDoCadastro,
  termoBusca,
  usePedidosHoje,
  type CadastroCliente,
  type ClienteCampo,
} from "./cliente";
import "./cliente-campo.css";
import { ComMicrofone } from "../../ui/Microfone";

type Escopo = "carteira" | "todos";


type Props = {
  aberto: boolean;
  onFechar: () => void;
  /** O cliente foi confirmado (escolhido na lista ou recém-cadastrado). O pedido em andamento não é tocado aqui. */
  onEscolher: (c: ClienteCampo) => void;
  /** Cliente já escolhido no pedido: aparece marcado ao abrir. */
  selecionadoId?: string;
  /** Costura do cadastro de cliente novo (padrão: passo a passo do E-01, online). O VC-08 passa a versão que funciona sem sinal. */
  Cadastro?: CadastroCliente;
};

/** Situação e crédito do cliente antes de confirmar a escolha. `hoje` = pedidos de hoje deste cliente. */
export function FichaDoCliente({ cliente, hoje }: { cliente: ClienteCampo; hoje?: number }) {
  const online = useRede().online;
  const ficha = useQuery({
    queryKey: ["clientes", "campo", "ficha", cliente.id],
    enabled: online && !cliente.provisorio,
    queryFn: () => api.call(api.client.GET("/clientes/{id}", { params: { path: { id: cliente.id } } })),
  });
  const f = ficha.data;
  // o que ocupa o limite é o que o servidor confere: contas em aberto e vendas aprovadas sem financeiro
  const uso = f ? creditoDoCadastro(f) : null;
  const disponivel = f ? sobraDoCadastro(f) : null;
  const estourou = disponivel !== null && disponivel < 0;
  const situacao = f?.situacao ?? cliente.situacao;
  return (
    <div className="cc-ficha" role="status" aria-label={`Situação de ${cliente.nome}`} data-testid="campo-cliente-ficha">
      <div className="cc-ficha-t">
        <b>{cliente.nome}</b>
        {situacao && <span className={`status ${situacaoClass[situacao] ?? ""}`}>{situacaoLabel[situacao] ?? situacao}</span>}
        {!!hoje && <span className="status s-info">{rotuloPedidosHoje(hoje)}</span>}
      </div>
      {cliente.provisorio ? (
        <small>Cliente novo: o cadastro é enviado quando houver conexão.</small>
      ) : !online ? (
        <small>Sem conexão: o crédito é conferido quando o pedido for enviado.</small>
      ) : ficha.isPending ? (
        <small>Consultando o crédito…</small>
      ) : ficha.isError ? (
        <small>Não foi possível consultar o crédito agora. Você pode continuar.</small>
      ) : oculto({ ...f, campos_ocultos: [] }, "credito") ? (
        <small>Crédito: {OCULTO}.</small>
      ) : disponivel === null ? (
        <small>Sem limite de crédito definido{Number(f?.limite_em_uso) > 0 ? ` · em aberto ${brl(f?.limite_em_uso)}` : ""}.</small>
      ) : (
        <small className={estourou ? "neg" : undefined}>
          Limite {brl(uso?.limite)} · em uso {brl(uso?.em_uso)} · {estourou ? `acima do limite em ${brl(-disponivel)}` : `disponível ${brl(disponivel)}`}
        </small>
      )}
    </div>
  );
}

/** Passo «Para quem é o pedido?»: busca por nome, CNPJ ou telefone, recentes, carteira, aviso de pedido hoje, crédito antes de confirmar e cadastro rápido. */
export function EscolherCliente({ aberto, onFechar, onEscolher, selecionadoId, Cadastro = CadastroRapidoCliente }: Props) {
  const { data: me } = useMe();
  const funcionarioId = me?.funcionario_id;
  const [q, setQ] = useState("");
  const [escopoEscolhido, setEscopo] = useState<Escopo | null>(null);
  const [marcado, setMarcado] = useState<ClienteCampo | null>(null);
  const [cadastrando, setCadastrando] = useState(false);
  const [recentes, setRecentes] = useState<ClienteCampo[]>([]);
  // a mesma pausa de `BuscaSelect`
  const termo = termoBusca(useDebouncedValor(q, 220));
  const rede = useRede();
  const online = rede.online;
  const pedidosHoje = usePedidosHoje(aberto && online);
  const dono = me ? escopoDe(me) : undefined;

  useEffect(() => {
    if (!aberto) return;
    setQ("");
    setEscopo(null);
    setMarcado(null);
    setRecentes(lerRecentes(funcionarioId));
  }, [aberto, funcionarioId]);

  const useContar = (escopo: Escopo) =>
    useQuery({
      queryKey: ["clientes", "campo", "n", escopo, funcionarioId, termo],
      enabled: aberto && !!dono && (escopo === "todos" || !!funcionarioId),
      networkMode: "always", // sem sinal a consulta cai nos clientes do aparelho (IndexedDB)
      queryFn: () => consultarClientes(dono!, { termo, vendedor_id: escopo === "carteira" ? funcionarioId : undefined, page: 1, per_page: 1 }).then((r) => r.total),
    });
  const nCarteira = useContar("carteira");
  const nTodos = useContar("todos");
  // Sem carteira (cliente nenhum com este vendedor), a folha abre direto em «Todos».
  const temCarteira = !!funcionarioId && (nCarteira.data ?? 0) > 0;
  const escopo: Escopo = escopoEscolhido ?? (funcionarioId && (temCarteira || nCarteira.isPending) ? "carteira" : "todos");

  const lista = useInfiniteQuery({
    queryKey: ["clientes", "campo", "lista", escopo, funcionarioId, termo],
    enabled: aberto && !!dono && (escopo === "todos" || !!funcionarioId),
    networkMode: "always",
    initialPageParam: 1,
    queryFn: ({ pageParam }) => consultarClientes(dono!, { termo, vendedor_id: escopo === "carteira" ? funcionarioId : undefined, page: pageParam }),
    getNextPageParam: (ultima, todas) => (todas.length * POR_PAGINA < ultima.total ? todas.length + 1 : undefined),
  });
  const itens = (lista.data?.pages ?? []).flatMap((p) => p.items);
  const total = lista.data?.pages[0]?.total ?? 0;

  const confirmar = (c: ClienteCampo) => {
    lembrarRecente(funcionarioId, c);
    onEscolher(c);
  };

  if (cadastrando)
    return (
      <Cadastro
        aoCadastrar={(c) => {
          setCadastrando(false);
          confirmar(c);
        }}
        aoFechar={() => setCadastrando(false)}
      />
    );

  const buscando = termo !== "";
  const rotuloLista = buscando ? "Resultados" : escopo === "carteira" ? "Minha carteira" : "Todos os clientes";
  const hoje = marcado ? pedidosHoje.data?.[marcado.id] : undefined;
  const rodape = (
    <div className="cc-rodape">
      {marcado && <FichaDoCliente cliente={marcado} hoje={hoje?.n} />}
      <div className="cc-acoes">
        {marcado ? (
          <button type="button" className="btn primary" data-testid="campo-cliente-usar" onClick={() => confirmar(marcado)}>
            Usar este cliente
          </button>
        ) : null}
        <button type="button" className="btn" data-testid="campo-cliente-novo" onClick={() => setCadastrando(true)}>
          <UserPlus className="ic" /> Cadastrar cliente novo
        </button>
      </div>
    </div>
  );

  return (
    <Sheet open={aberto} onClose={onFechar} title="Cliente do pedido" footer={rodape}>
      <div className="campo-cli">
        <label className="cc-busca">
          <MagnifyingGlass className="ic" aria-hidden />
          <ComMicrofone aoTexto={setQ}>
            <input
              autoFocus={false}
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder="Nome, CNPJ ou telefone"
              aria-label="Buscar cliente por nome, CNPJ ou telefone"
              inputMode="search"
              enterKeyHint="search"
              autoComplete="off"
            />
          </ComMicrofone>
        </label>

        {funcionarioId && (temCarteira || escopo === "carteira") && (
          <div className="cc-seg" role="group" aria-label="Filtro de clientes">
            <button type="button" aria-pressed={escopo === "carteira"} onClick={() => setEscopo("carteira")}>
              Minha carteira · {nCarteira.data ?? "…"}
            </button>
            <button type="button" aria-pressed={escopo === "todos"} onClick={() => setEscopo("todos")}>
              Todos · {nTodos.data ?? "…"}
            </button>
          </div>
        )}

        {!buscando && recentes.length > 0 && (
          <section aria-label="Recentes">
            <h3 className="cc-lab">Recentes</h3>
            <div className="cc-rec">
              {recentes.map((c) => (
                <button type="button" key={c.id} className="cc-chip" aria-pressed={marcado?.id === c.id} onClick={() => setMarcado(c)}>
                  <span className="cc-av" aria-hidden>{iniciais(c.nome)}</span>
                  <span className="cc-chip-n">{c.nome}</span>
                </button>
              ))}
            </div>
          </section>
        )}

        {!online && <p role="status" className="cc-msg" data-testid="campo-cliente-offline">Sem conexão: exibindo os clientes salvos neste aparelho.</p>}
        {pedidosHojeFalharam(pedidosHoje) && <ErroOpcoes q={pedidosHoje} oque="os pedidos de hoje dos clientes" />}
        <h3 className="cc-lab">{rotuloLista}</h3>
        <div role="listbox" aria-label={rotuloLista} className="cc-lista">
          {itens.map((c) => {
            const h = pedidosHoje.data?.[c.id];
            const meta = [docDe(c), [c.cidade, c.uf].filter(Boolean).join("/")].filter(Boolean).join(" · ");
            return (
              <button type="button" role="option" aria-selected={marcado?.id === c.id || (!marcado && selecionadoId === c.id)} key={c.id} className="cc-row" onClick={() => setMarcado(c)}>
                <span className="cc-av" aria-hidden>{iniciais(c.nome)}</span>
                <span className="cc-tx">
                  <b>{c.nome}</b>
                  {c.razaoSocial && c.razaoSocial !== c.nome && <small>{c.razaoSocial}</small>}
                  {meta && <small>{meta}</small>}
                </span>
                <span className="cc-r">
                  {c.provisorio && <span className="status s-wait" data-testid="campo-cliente-novo-selo">Novo · sincroniza</span>}
                  {h && <span className="status s-info">{rotuloPedidosHoje(h.n)}</span>}
                  {c.situacao === "atrasado" && <span className="status s-atraso">Atrasado</span>}
                </span>
              </button>
            );
          })}
        </div>
        {lista.isPending && !lista.isError && <p role="status" className="cc-msg"><Spinner label="Buscando" /></p>}
        {lista.isError && <p role="status" className="cc-msg">Não foi possível buscar agora. Confira a conexão e tente novamente.</p>}
        {lista.isSuccess && itens.length === 0 && (
          <p role="status" className="cc-msg">
            {!online && !itens.length && buscando ? (
              "Nenhum cliente salvo no aparelho com essa busca. Sem conexão, é possível apenas buscar entre eles ou cadastrar um novo."
            ) : escopo === "carteira" && (nTodos.data ?? 0) > 0 ? (
              <>
                Nenhum cliente na sua carteira{buscando ? " com essa busca" : ""}.{" "}
                <button type="button" className="cc-link" onClick={() => setEscopo("todos")}>Buscar em todos os clientes</button>
              </>
            ) : (
              "Nenhum cliente encontrado. Cadastre abaixo."
            )}
          </p>
        )}
        {lista.hasNextPage && (
          <button type="button" className="btn cc-mais" onClick={() => lista.fetchNextPage()} disabled={lista.isFetchingNextPage}>
            {lista.isFetchingNextPage ? "Carregando…" : `Ver mais (${itens.length} de ${total})`}
          </button>
        )}
      </div>
    </Sheet>
  );
}
