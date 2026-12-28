// O esqueleto do fluxo «Novo pedido» (catálogo → cliente → pagamento → revisão → pedido enviado), de onde o CEL-05 parte.
// Aqui os produtos e o envio são de mentira; numa tela de verdade entram a LinhaProduto, o `pages/campo/Stepper` para a
// quantidade, as folhas «Itens do pedido», «Novo cliente» e «Parcelas» e a gravação.
import { ShoppingCartSimple } from "@phosphor-icons/react";
import { useMemo, useRef, useState } from "react";
import { brl } from "../../../lib/format";
import { plural } from "../../../lib/plural";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { sinalDeLeitura } from "../../../lib/sinal-leitura";
import { fonteLocal } from "../az";
import { RodapeTarefa } from "../Barra";
import { levarAoCampo } from "../falta";
import { somar } from "../grupos";
import { Folha } from "../Folha";
import { Linha } from "../Linha";
import { ListaAZ } from "../ListaAZ";
import { Passos } from "../Passos";
import { Pilulas } from "../Pilulas";
import { Secao } from "../Secao";
import { Tela } from "../Tela";
import { Topo } from "../Topo";
import { CARTEIRA, type Cliente } from "./dados";
import { useVoltar } from "./navegar";

const PRODUTOS = [
  { id: "sabao", nome: "Sabão em pó 800 g", preco: 12.9 },
  { id: "amaciante", nome: "Amaciante concentrado 1,5 L", preco: 18.5 },
  { id: "detergente", nome: "Detergente neutro 500 mL", preco: 2.79 },
  { id: "desinfetante", nome: "Desinfetante de eucalipto 2 L", preco: 9.4 },
  { id: "esponja", nome: "Esponja multiuso, pacote com quatro", preco: 6.25 },
];
type Forma = "boleto" | "cartao" | "pix";
const FORMAS: { valor: Forma; rotulo: string }[] = [
  { valor: "boleto", rotulo: "Boleto" },
  { valor: "cartao", rotulo: "Cartão" },
  { valor: "pix", rotulo: "Pix" },
];
const CLIENTES = CARTEIRA.slice(0, 200);

export function CenaPedido() {
  const voltar = useVoltar();
  const [atual, setAtual] = useState(0);
  const [itens, setItens] = useState<ReadonlyMap<string, number>>(new Map());
  const [cliente, setCliente] = useState<Cliente | null>(null);
  const [forma, setForma] = useState<Forma | null>(null);
  const [envio, setEnvio] = useState<"montando" | "enviando" | "enviado">("montando");
  const [vendoItens, setVendoItens] = useState(false);
  const catalogo = useRef<HTMLUListElement>(null);
  const clientes = useRef<HTMLDivElement>(null);
  const formas = useRef<HTMLDivElement>(null);
  const carteira = useMemo(() => fonteLocal(CLIENTES, (c) => c.nome), []);
  const saida = useSaidaSegura(envio === "montando" && (itens.size > 0 || cliente !== null));

  const noPedido = PRODUTOS.filter((p) => itens.has(p.id));
  const unidades = noPedido.reduce((s, p) => s + itens.get(p.id)!, 0);
  const total = brl(somar(noPedido, (p) => p.preco * itens.get(p.id)!));
  const adicionar = (id: string) => setItens((m) => new Map(m).set(id, (m.get(id) ?? 0) + 1));
  const excluir = (id: string) => setItens((m) => new Map([...m].filter(([k]) => k !== id)));

  // fora dos Passos: o «voltar» daqui sai do fluxo, e não volta à revisão de um pedido já enviado
  if (envio === "enviado")
    return (
      <Tela
        nome="pedido-enviado"
        topo={<Topo titulo="Pedido enviado" aoVoltar={voltar} />}
        rodape={
          <RodapeTarefa
            secundaria={{ rotulo: "Enviar cópia ao cliente", aoTocar: () => undefined }}
            acao={{ rotulo: "Criar novo pedido", aoTocar: () => (setItens(new Map()), setCliente(null), setForma(null), setAtual(0), setEnvio("montando")) }}
          />
        }
      >
        <dl className="cel-cartao cel-dados">
          <div>
            <dt>Cliente</dt>
            <dd>{cliente?.nome}</dd>
          </div>
          <div>
            <dt>Total</dt>
            <dd>{total}</dd>
          </div>
        </dl>
      </Tela>
    );

  return (
    <>
      <Passos
        nome="pedido"
        titulo="Novo pedido"
        acoes={[{ rotulo: "Itens do pedido", icone: ShoppingCartSimple, selo: unidades, aoTocar: () => setVendoItens(true) }]}
        atual={atual}
        aoMudar={setAtual}
        aoVoltar={voltar}
        aoConcluir={() => {
          setEnvio("enviando");
          window.setTimeout(() => (sinalDeLeitura("ok", true), setEnvio("enviado")), 700); // debounce:ok é a demora de mentira do envio
        }}
        rotuloConcluir="Enviar pedido"
        salvando={envio === "enviando"}
        rotuloSalvando="Enviando…"
        resumo={{ rotulo: "Total", valor: total }}
        saida={saida}
        passos={[
          {
            id: "catalogo",
            titulo: "Catálogo",
            falta: itens.size ? null : { texto: "Adicione um item", ir: () => levarAoCampo(catalogo.current?.querySelector<HTMLElement>("button") ?? null) },
            conteudo: (
              <ul ref={catalogo} className="cel-cartao" aria-label="Produtos">
                {PRODUTOS.map((p) => (
                  <Linha key={p.id} titulo={p.nome} secundaria={itens.has(p.id) ? `Quantidade ${itens.get(p.id)}` : undefined} valor={brl(p.preco)} aoTocar={() => adicionar(p.id)} />
                ))}
              </ul>
            ),
          },
          {
            id: "cliente",
            titulo: "Cliente",
            falta: cliente ? null : { texto: "Selecione o cliente", ir: () => levarAoCampo(clientes.current?.querySelector<HTMLElement>(".cel-linha button") ?? null) },
            conteudo: (
              <div ref={clientes}>
                <ListaAZ
                  fonte={carteira}
                  consulta={{ isLoading: false, isError: false, data: CLIENTES, error: null, refetch: () => undefined }}
                  oque="os clientes"
                  rotulo="Clientes"
                  vazio={null}
                  chave={(c) => c.id}
                  marca={(c) => c.id === cliente?.id}
                  linha={(c) => <Linha titulo={c.nome} secundaria={c.cidade} valor={c.id === cliente?.id ? "Selecionado" : undefined} aoTocar={() => setCliente(c)} />}
                />
              </div>
            ),
          },
          {
            id: "pagamento",
            titulo: "Pagamento",
            falta: forma ? null : { texto: "Selecione o pagamento", ir: () => levarAoCampo(formas.current?.querySelector<HTMLElement>("button") ?? null) },
            conteudo: (
              <div ref={formas}>
                <Pilulas rotulo="Forma de pagamento" opcoes={FORMAS} valor={forma} aoEscolher={setForma} />
              </div>
            ),
          },
          {
            id: "revisao",
            titulo: "Revisão",
            conteudo: (
              <>
                <dl className="cel-cartao cel-dados">
                  <div>
                    <dt>Cliente</dt>
                    <dd>{cliente?.nome}</dd>
                  </div>
                  <div>
                    <dt>Forma de pagamento</dt>
                    <dd>{FORMAS.find((f) => f.valor === forma)?.rotulo}</dd>
                  </div>
                </dl>
                <Secao titulo="Itens do pedido" resumo={`${unidades} ${plural(unidades, "unidade", "unidades")}`} acao={{ rotulo: "Alterar itens", aoTocar: () => setVendoItens(true) }}>
                  <ul className="cel-cartao" aria-label="Itens da revisão">
                    {noPedido.map((p) => (
                      <Linha key={p.id} titulo={p.nome} secundaria={`Quantidade ${itens.get(p.id)}`} valor={brl(p.preco * itens.get(p.id)!)} />
                    ))}
                  </ul>
                </Secao>
              </>
            ),
          },
        ]}
      />
      <Folha aberta={vendoItens} titulo="Itens do pedido" onFechar={() => setVendoItens(false)}>
        {noPedido.length === 0 ? (
          <p>Nenhum item no pedido.</p>
        ) : (
          <ul className="cel-cartao" aria-label="Itens">
            {noPedido.map((p) => (
              <li key={p.id} className="cel-linha">
                <div className="cel-linha-alvo">
                  <span className="cel-linha-texto">
                    <span className="cel-linha-titulo">{p.nome}</span>
                    <span className="cel-linha-sec">{`Quantidade ${itens.get(p.id)}`}</span>
                  </span>
                  <button type="button" className="cel-link" aria-label={`Excluir ${p.nome}`} onClick={() => excluir(p.id)}>
                    Excluir
                  </button>
                </div>
              </li>
            ))}
          </ul>
        )}
      </Folha>
    </>
  );
}
