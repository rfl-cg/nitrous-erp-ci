import { ApiError, type Schemas } from "@nitrous/api-client";
import { Minus, Plus, ShoppingCart, WifiSlash } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useMemo, useRef, useState } from "react";
import { hojeISO } from "../../lib/datas";
import { msgErroSimples } from "../../lib/erro";
import { brl } from "../../lib/format";
import { comUnidade, numeroAte } from "../../lib/numeros";
import { escopoDe } from "../../lib/offline/armazem";
import { api, useMe } from "../../lib/session";
import { Empty, Spinner, useToast } from "../../ui/ui";
import { LinhaProduto } from "../../ui/LinhaProduto";
import { itensDoCatalogo } from "./repetir";
import { useCarrinho } from "./carrinho";
import { Cheio, SeloPromo } from "./Promo";
import { calcularPromocoes, promocaoDoProduto } from "./promocoes-calculo";
import { useRegrasCampo } from "./regras";
import "./campo.css";
import "./pedido.css";
import "./crm-campo.css";
import "./crm-campo-f2.css";

type Item = Schemas["SugestaoItem"];
type Origem = "" | Item["origem"];
const ORIGENS: { v: Origem; l: string }[] = [{ v: "", l: "Todas" }, { v: "costuma_levar", l: "Compras recorrentes" }, { v: "faltou", l: "Item em falta" }, { v: "parecidos", l: "Parecidos" }];
const ROTULO: Record<Item["origem"], string> = { costuma_levar: "Compras recorrentes", faltou: "Item em falta", parecidos: "Clientes parecidos" };
// os números da sugestão vêm da API (ponto decimal), não de digitação
const num = (s: string) => Number(s) || 0;
const qtdTxt = (n: number) => numeroAte(n, 3);

/**
 * Sugestão de pedido (CRM de campo, fase 2): o que o cliente costuma levar, o que faltou e o que clientes parecidos levam, com a
 * quantidade ajustada ao saldo da loja. «Adicionar» só preenche o carrinho que já existe (o pedido segue o fluxo do Modo vendedor).
 */
export function CampoSugestao() {
  const c = useCarrinho();
  const nav = useNavigate();
  const toast = useToast();
  const me = useMe().data;
  const [origem, setOrigem] = useState<Origem>("");
  const [qtd, setQtd] = useState<Record<string, number>>({});
  const [ocupado, setOcupado] = useState(false);
  const iniciado = useRef<string | null>(null);
  const cliente = c.cliente;
  const q = useQuery({
    queryKey: ["crm", "sugestao", cliente?.id],
    enabled: !!cliente,
    retry: false,
    staleTime: 30_000,
    queryFn: () => api.call(api.client.GET("/crm-campo/clientes/{cliente_id}/sugestao-pedido", { params: { path: { cliente_id: cliente!.id } } })),
  });
  const todos = useMemo(() => q.data?.itens ?? [], [q.data]);
  // vêm marcados todos os itens com saldo, na quantidade sugerida; o vendedor ajusta ou tira
  useEffect(() => {
    if (!q.data || iniciado.current === q.data.gerado_em) return;
    iniciado.current = q.data.gerado_em;
    setQtd(Object.fromEntries(q.data.itens.filter((i) => !i.sem_estoque && num(i.quantidade) > 0).map((i) => [i.item_id, num(i.quantidade)])));
  }, [q.data]);
  const lista = useMemo(() => todos.filter((i) => !origem || i.origem === origem), [todos, origem]);
  const marcados = todos.filter((i) => (qtd[i.item_id] ?? 0) > 0);
  const cheio = marcados.reduce((t, i) => t + (qtd[i.item_id] ?? 0) * num(i.preco), 0);
  // campo-54: a promoção do que está marcado, nas quantidades escolhidas (leve N pague M e combo entram aqui)
  const { promos } = useRegrasCampo();
  const descontos = calcularPromocoes(marcados.map((i) => ({ item_id: i.item_id, pai_id: i.pai_id, grupo_id: i.grupo_id, qtd: qtd[i.item_id] ?? 0, valor: num(i.preco) })), promos?.promocoes ?? [], hojeISO());
  const promoDe = new Map(marcados.map((i, k) => [i.item_id, descontos[k]]));
  const total = cheio - descontos.reduce((t, d) => t + (d?.desconto ?? 0), 0);
  const conta = (o: Origem) => (o === "" ? q.data?.totais.todas : o === "costuma_levar" ? q.data?.totais.costuma_levar : o === "faltou" ? q.data?.totais.faltou : q.data?.totais.parecidos) ?? 0;

  const mudar = (i: Item, d: number) => setQtd((m) => {
    const saldo = i.saldo != null ? num(i.saldo) : Infinity;
    const n = Math.min(Math.max(0, (m[i.item_id] ?? 0) + d), saldo);
    const { [i.item_id]: _, ...resto } = m;
    return n > 0 ? { ...resto, [i.item_id]: n } : resto;
  });

  const adicionar = async () => {
    if (!me || marcados.length === 0) return;
    setOcupado(true);
    try {
      const catalogo = await itensDoCatalogo(escopoDe(me), marcados.map((i) => i.pai_id));
      let feitos = 0;
      let falhas = 0;
      for (const i of marcados) {
        const prod = catalogo.find((p) => p.id === i.pai_id);
        const variacao = i.item_id !== i.pai_id ? prod?.variacoes.find((v) => v.item_id === i.item_id) : undefined;
        if (!prod || (i.item_id !== i.pai_id && !variacao)) { falhas++; continue; }
        c.adicionar(prod, { quantidade: qtd[i.item_id], variacao });
        feitos++;
      }
      if (falhas > 0) toast(`${falhas} ${falhas === 1 ? "item não está" : "itens não estão"} mais no catálogo e não foi incluído.`, "erro");
      if (feitos > 0) void nav({ to: "/campo/pedido" });
    } catch (e) {
      toast(msgErroSimples(e, "Sem conexão para conferir o catálogo. Tente novamente."), "erro");
    } finally {
      setOcupado(false);
    }
  };

  if (!c.carregado) return <div className="cp-pg" />;
  if (!cliente) {
    return <div className="cp-pg"><Empty icon={<ShoppingCart className="ic lg" />} title="Selecione o cliente primeiro" text="A sugestão vem do histórico de compras do cliente do pedido." action={<button type="button" className="btn primary" onClick={() => void nav({ to: "/campo/pedido" })}>Abrir o pedido</button>} /></div>;
  }
  return (
    <div className="cp-pg" data-testid="campo-sugestao">
      <div className="sg-chips" role="group" aria-label="Origem da sugestão">
        {ORIGENS.map((o) => <button type="button" key={o.v} className="sg-chip" aria-pressed={origem === o.v} onClick={() => setOrigem(o.v)} data-testid={`sugestao-chip-${o.v || "todas"}`}>{o.l}<span className="count num">{conta(o.v)}</span></button>)}
      </div>
      {q.isLoading && <div className="cp-centro"><Spinner /></div>}
      {q.isError && <Empty icon={<WifiSlash className="ic lg" />} title="Sugestão indisponível" text={q.error instanceof ApiError ? q.error.message : "A sugestão exige conexão. Abra novamente após a reconexão."} action={<button type="button" className="btn" onClick={() => void q.refetch()}>Tentar novamente</button>} />}
      {q.data && (
        <>
          <p className="crm-aviso info" role="status">
            <span>{q.data.compras > 0 ? `Elaborada com o histórico de ${q.data.compras} ${q.data.compras === 1 ? "compra" : "compras"}` : "Este cliente ainda não tem compras nos últimos 180 dias"}{q.data.parecidos > 0 ? ` e com ${q.data.parecidos} clientes parecidos da região` : ""}. Ajuste as quantidades e adicione.</span>
          </p>
          {lista.length === 0 ? <Empty title="Nada para sugerir" text="Sem histórico suficiente para sugerir itens deste cliente." /> : (
            <ul className="sg-lista" data-testid="sugestao-lista">
              {lista.map((i) => {
                const n = qtd[i.item_id] ?? 0;
                const promo = promoDe.get(i.item_id);
                // uma unidade ainda não marcada: o preço já com a promoção que vale sem condição
                const uma = n === 0 && i.preco && promos?.promocoes?.length ? promocaoDoProduto({ item_id: i.item_id, pai_id: i.pai_id, grupo_id: i.grupo_id }, num(i.preco), promos.promocoes, hojeISO()) : null;
                return (
                  <LinhaProduto
                    key={i.item_id}
                    className={`sg lp-com-controle ${n > 0 ? "on" : ""} ${i.sem_estoque ? "sem" : ""}`}
                    data-testid="sugestao-item"
                    data-origem={i.origem}
                    foto={i.foto_id}
                    nome={<b>{i.nome}</b>}
                    secundaria={i.motivo}
                    colunas={[
                      n > 0 && {
                        titulo: "Quantidade",
                        valor: (
                          <span className="sg-stp" role="group" aria-label={`Quantidade de ${i.nome}`}>
                            <button type="button" aria-label={`Menos ${i.nome}`} onClick={() => mudar(i, -1)}><Minus className="ic" /></button>
                            <b className="num" aria-live="polite">{comUnidade(qtdTxt(n), i.unidade)}</b>
                            <button type="button" aria-label={`Mais ${i.nome}`} onClick={() => mudar(i, 1)}><Plus className="ic" /></button>
                          </span>
                        ),
                      },
                      !!i.preco && {
                        titulo: "Preço",
                        valor: <>{uma?.por !== undefined && <Cheio de={num(i.preco)} />}{brl(uma?.por ?? i.preco)}</>,
                      },
                      n > 0 && !!i.preco && {
                        titulo: "Total",
                        valor: <>{promo && <Cheio de={n * num(i.preco)} />}{brl(n * num(i.preco) - (promo?.desconto ?? 0))}</>,
                      },
                    ]}
                    controle={n === 0 ? <button type="button" className="sg-add" aria-label={`Adicionar ${i.nome}`} disabled={i.sem_estoque} onClick={() => setQtd((m) => ({ ...m, [i.item_id]: Math.max(1, Math.min(num(i.quantidade) || 1, i.saldo != null ? num(i.saldo) : Infinity)) }))}><Plus className="ic" /></button> : undefined}
                  >
                    <span className={`sg-why ${i.origem}`}>{ROTULO[i.origem]}</span>
                    {i.sem_estoque && <small className="sg-obs" data-testid="sugestao-sem-estoque">Sem saldo na loja: não é possível adicionar agora.</small>}
                    {i.limitado_pelo_estoque && <small className="sg-obs">Quantidade limitada ao saldo da loja ({i.saldo}).</small>}
                    <SeloPromo origem={promo?.origem ?? uma?.texto} />
                  </LinhaProduto>
                );
              })}
            </ul>
          )}
          <div className="sg-fim" aria-hidden="true" />
          <div className="cp-sum" data-testid="sugestao-rodape">
            <div className="cp-sum-tot"><span>{marcados.length} {marcados.length === 1 ? "item selecionado" : "itens selecionados"}</span><b className="num" data-testid="sugestao-total">{cheio - total > 0.004 && <Cheio de={cheio} />}{brl(total)}</b></div>
            <button type="button" className="btn primary cp-cta-pedido" disabled={marcados.length === 0 || ocupado} onClick={() => void adicionar()} data-testid="sugestao-adicionar">
              Adicionar {marcados.length} {marcados.length === 1 ? "item" : "itens"} ao pedido
            </button>
          </div>
        </>
      )}
    </div>
  );
}
