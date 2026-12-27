import { MagnifyingGlass, X } from "@phosphor-icons/react";
import { hojeISO } from "../../lib/datas";
import { saldoVendavel } from "./alternativas-regras";
import { useNavigate } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";
import type { Schemas } from "@nitrous/api-client";
import { escopoDe } from "../../lib/offline/armazem";
import { useMe } from "../../lib/session";
import { Empty, Spinner } from "../../ui/ui";
import { chaveGrupo, consulta, Itens, type Filtros } from "./Catalogo";
import { precoPadrao, type RegrasPromo } from "./carrinho";
import { PrecoProduto } from "./Promo";
import { useRegrasCampo } from "./regras";
import { consultarCatalogo } from "./catalogo-local";
import { estadoApresentacao } from "../../lib/apresentacao-estado";
import { FotoProduto } from "../../ui/FotoProduto";
import "./apresentacao.css";
import { fmtData } from "../../lib/datas";
import { useDebouncedValor } from "../../lib/debounce";
import { radiosTeclado } from "../../ui/useAbasTeclado";
import { ComMicrofone } from "../../ui/Microfone";

type Item = Schemas["CampoItem"];

/** Tempo que o dedo (ou a tecla) fica pressionado no «Sair»: um toque sem querer do cliente não tira o catálogo da tela. */
const SEGURAR_MS = 1200;

/** Preço na tabela escolhida; sem escolha (ou se o produto não tem essa tabela), o padrão do próprio produto. */
const precoDe = (i: Item, tabelaId: string) => i.precos.find((p) => p.tabela_id === tabelaId)?.valor ?? precoPadrao(i);

/** Cartão da apresentação: foto grande, nome, preço da tabela e disponibilidade (nunca o saldo). Sem botão de compra. */
function CartaoCliente({ i, tabelaId, promos }: { i: Item; tabelaId: string; promos: RegrasPromo | undefined }) {
  const preco = precoDe(i, tabelaId);
  const disponivel = i.tipo === "servico" || saldoVendavel(i, hojeISO()) > 0; // ALT-01b: todo vencido não é «Disponível»
  return (
    <>
      <FotoProduto id={i.foto_id} nome={i.nome} w={320} cheia />
      <div className="cp-gc-in">
        <div className="cp-gc-nm">{i.nome}</div>
        {Number(preco) > 0 && <div><PrecoProduto item={i} preco={preco} unidade={i.unidade} promos={promos} className="cp-gc-pz num" /></div>}
        <div className={`cp-gc-st ${disponivel ? "" : "no"}`} data-testid="cliente-disponibilidade">{disponivel ? "Disponível" : "Indisponível agora"}</div>
      </div>
    </>
  );
}

/** «Sair da apresentação»: exige segurar (toque longo, ou Enter/Espaço mantido). Um toque curto só explica como sair. */
function BotaoSair({ onSair }: { onSair: () => void }) {
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const [segurando, setSegurando] = useState(false);
  const [dica, setDica] = useState(false);
  const soltar = () => {
    if (timer.current) clearTimeout(timer.current);
    timer.current = null;
    setSegurando(false);
  };
  const apertar = () => {
    if (timer.current) return;
    setSegurando(true);
    timer.current = setTimeout(() => {
      soltar();
      onSair();
    }, SEGURAR_MS);
  };
  useEffect(() => () => void (timer.current && clearTimeout(timer.current)), []);
  useEffect(() => {
    if (!dica) return;
    const t = setTimeout(() => setDica(false), 2500);
    return () => clearTimeout(t);
  }, [dica]);
  return (
    <div className="cp-apr-sair">
      <button
        type="button"
        className={`btn sm ${segurando ? "segurando" : ""}`}
        data-testid="cliente-sair"
        aria-label="Sair da apresentação (segure o botão)"
        onPointerDown={apertar}
        onPointerUp={soltar}
        onPointerLeave={soltar}
        onPointerCancel={soltar}
        onContextMenu={(e) => e.preventDefault()}
        onKeyDown={(e) => {
          if (e.key !== "Enter" && e.key !== " ") return;
          e.preventDefault();
          if (!e.repeat) apertar();
        }}
        onKeyUp={(e) => (e.key === "Enter" || e.key === " ") && soltar()}
        onClick={() => setDica(true)}
      >
        <span className="cp-apr-prog" aria-hidden />
        <span className="cp-apr-sair-t">Sair</span>
      </button>
      {dica && <span className="cp-apr-dica" role="status" data-testid="cliente-dica-sair">Segure para sair</span>}
    </div>
  );
}

/**
 * Catálogo para o cliente (VC-10): o vendedor entrega o aparelho e o cliente folheia. Tela cheia, sempre clara, foto primeiro,
 * preço da tabela escolhida e «Disponível»/«Indisponível agora». Sem custo (o servidor nem manda: `para_cliente`), sem margem,
 * sem saldo, sem editar nem comprar. Só na tela (sem link público nem PDF). Reaproveita a lista e a consulta do catálogo do vendedor.
 */
export function CampoApresentacao() {
  const { data: me } = useMe();
  const nav = useNavigate();
  const [texto, setTexto] = useState("");
  const q = useDebouncedValor(texto.trim(), 120);
  const [grupo, setGrupo] = useState<string>(""); // "" = todos
  const [tabela, setTabela] = useState("");

  // o «voltar» do aparelho não leva o cliente ao app do vendedor: enquanto a apresentação está ativa, o `CampoLayout` devolve
  // qualquer outra rota para cá; só a saída segurada a desliga
  const sair = () => {
    estadoApresentacao.ativa = false;
    void nav({ to: "/campo" });
  };

  const filtros: Filtros = { q, comEstoque: false, como: false, cliente: true };
  // grupos, contagens e as tabelas de preço da loja (vistas nos primeiros itens)
  const resumo = useQuery({
    queryKey: ["campo", "catalogo", "resumo-cliente", q],
    // com o aparelho por baixo: sem sinal a apresentação continua (a regra de estoque do vendedor é aplicada no aparelho)
    queryFn: () => consultarCatalogo(escopoDe(me!), consulta(filtros, { per_page: 50 })),
    enabled: !!me,
    networkMode: "always",
    placeholderData: (anterior) => anterior,
  });
  const tabelas = useMemo(() => {
    const m = new Map<string, { nome: string; padrao: boolean; daLoja: boolean }>();
    for (const i of resumo.data?.items ?? []) for (const p of i.precos) if (!m.has(p.tabela_id)) m.set(p.tabela_id, { nome: p.nome, padrao: p.padrao, daLoja: !!p.da_loja });
    const todas = [...m.entries()].map(([id, v]) => ({ id, ...v }));
    // com tabela da loja, a ordem não muda conforme o primeiro produto tenha ou não preço nela
    if (todas.some((t) => t.daLoja)) todas.sort((a, b) => Number(b.daLoja) - Number(a.daLoja) || a.nome.localeCompare(b.nome, "pt-BR"));
    return todas;
  }, [resumo.data]);
  // a opção marcada antes de o cliente escolher: a tabela da loja, quando há (`padrao` varia de um produto para outro)
  const tabelaId = tabela || (tabelas.find((t) => t.daLoja) ?? tabelas.find((t) => t.padrao) ?? tabelas[0])?.id || "";
  const grupos = resumo.data?.grupos ?? [];
  const nada = () => undefined;
  const { promos } = useRegrasCampo();
  // os cartões recebem só a escolha do cliente: sem ela, cada produto sai pelo preço padrão dele (o da loja ou, sem preço lá, o da tabela padrão)
  const cartao = (i: Item) => <CartaoCliente i={i} tabelaId={tabela} promos={promos} />;
  const hoje = fmtData(new Date());

  return (
    <div className="cp-apr" data-testid="campo-apresentacao">
      <header className="cp-apr-top">
        <span className="mark" aria-hidden="true">n</span>
        <div className="cp-tt">
          <h1>{me?.loja_atual.nome ?? "Catálogo"}</h1>
          <small>Catálogo exclusivo para {hoje}</small>
        </div>
        <BotaoSair onSair={sair} />
      </header>
      <main className="cp-apr-corpo">
        {tabelas.length > 1 && (
          <div className="cp-apr-tabelas" role="radiogroup" aria-label="Tabela de preços" {...radiosTeclado()} data-testid="cliente-tabelas">
            {tabelas.map((t) => (
              <button key={t.id} type="button" role="radio" aria-checked={t.id === tabelaId} className={t.id === tabelaId ? "on" : ""} onClick={() => setTabela(t.id)}>{t.nome}</button>
            ))}
          </div>
        )}
        <label className="cp-busca">
          <MagnifyingGlass className="ic" />
          <ComMicrofone aoTexto={setTexto}>
            <input type="search" inputMode="search" placeholder="Buscar produto" aria-label="Buscar produto" value={texto} onChange={(e) => setTexto(e.target.value)} />
          </ComMicrofone>
          {texto && (
            <button type="button" className="cp-busca-x" aria-label="Limpar busca" onClick={() => setTexto("")}><X className="ic" /></button>
          )}
        </label>
        {grupos.length > 1 && !q && (
          <div className="cp-chips cp-apr-grupos" role="group" aria-label="Grupos de produtos">
            <button type="button" className={`cp-chip ${grupo === "" ? "on" : ""}`} aria-pressed={grupo === ""} onClick={() => setGrupo("")}>Todos</button>
            {grupos.map((g) => (
              <button key={chaveGrupo(g)} type="button" className={`cp-chip ${grupo === chaveGrupo(g) ? "on" : ""}`} aria-pressed={grupo === chaveGrupo(g)} onClick={() => setGrupo(chaveGrupo(g))}>{g.nome}</button>
            ))}
          </div>
        )}
        {resumo.isPending ? (
          <div className="cp-centro"><Spinner /></div>
        ) : resumo.isError ? (
          <Empty title="Não foi possível carregar o catálogo" text="Confira a conexão e tente novamente." action={<button className="btn" onClick={() => void resumo.refetch()}>Tentar novamente</button>} />
        ) : !resumo.data.total ? (
          <Empty title={q ? "Nenhum produto encontrado" : "Catálogo vazio"} text={q ? "Tente outro nome." : "Nenhum produto disponível no momento."} />
        ) : (
          <Itens key={q ? "busca" : grupo} grupo={q ? undefined : grupo || undefined} f={filtros} visaoCompleta={false} onAbrir={nada} onAdicionar={nada} cartao={cartao} />
        )}
      </main>
    </div>
  );
}
