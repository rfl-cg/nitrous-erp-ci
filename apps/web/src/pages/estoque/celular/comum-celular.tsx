// Peças compartilhadas entre as telas de estoque no celular (CEL-12): período em folha, seleção de loja,
// leitor de código em folha, nomes de origem de movimento e formatação segura de custo.
import { Barcode, Check } from "@phosphor-icons/react";
import { useId, useLayoutEffect, useState } from "react";
import { extrairCodigo } from "../../../lib/codigo-produto";
import { msgErroSimples } from "../../../lib/erro";
import { brl } from "../../../lib/format";
import { parseNum } from "../../../lib/numeros";
import { api } from "../../../lib/session";
import { sinalDeLeitura } from "../../../lib/sinal-leitura";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha } from "../../../ui/celular/Folha";
import { Leitor } from "../../../ui/celular/Leitor";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Button, useToast } from "../../../ui/ui";
import { atalhosDePeriodo, BuscaItem, dataBRd, type Periodo, type Sugestao } from "../comum";
import "./estoque-celular.css";

/** Mapa completo de origens de movimentação de estoque (compartilhado entre movimentações e detalhes). */
export const ORIGEM_MOV: Record<string, string> = {
  saldo_inicial: "Saldo inicial",
  cadastro: "Cadastro do produto",
  ajuste: "Ajuste",
  contagem: "Contagem",
  estorno_contagem: "Estorno de contagem",
  estorno_migracao: "Importação desfeita",
  zerar: "Estoque zerado",
  transferencia: "Transferência",
  compra: "Compra",
  estorno_compra: "Estorno de compra",
  devolucao_compra: "Devolução ao fornecedor",
  venda: "Venda",
  estorno_venda: "Estorno de venda",
  devolucao: "Devolução de venda",
  perda: "Perda",
};

/** Destino ao tocar numa movimentação com documento de origem. */
export function destinoDoMovimento(m: { origem: string; origem_id?: string | null }): { to: string; params?: Record<string, string>; search?: Record<string, string> } | null {
  const id = m.origem_id;
  if (!id) return null;
  switch (m.origem) {
    case "venda":
    case "estorno_venda":
      return { to: "/vendas/$id", params: { id } };
    case "compra":
    case "estorno_compra":
      return { to: "/estoque/compras-produtos", search: { compra: id } };
    case "ajuste":
    case "perda":
    case "zerar":
      return { to: "/estoque/ajustes", search: { abrir: id } };
    case "transferencia":
      return { to: "/estoque/transferencias", search: { abrir: id } };
    case "contagem":
    case "estorno_contagem":
      return { to: "/estoque/contagens/$id", params: { id } };
    case "devolucao":
      return { to: "/vendas/devolucoes" };
    case "devolucao_compra":
      return { to: "/estoque/compras-produtos" };
    default:
      return null;
  }
}

/** Formata custo com segurança: ausente ou inválido vira «Sem custo», nunca «R$ NaN». */
export function textoCusto(v?: string | number | null): string {
  if (v === undefined || v === null || v === "") return "Sem custo";
  const n = typeof v === "number" ? v : parseNum(v);
  if (!Number.isFinite(n)) return "Sem custo";
  return brl(n);
}

/** Sobe ao topo ao montar uma tela/etapa (sempre com chaves: browsers modernos devolvem promessa se omitir). */
export function useRolarAoTopo() {
  useLayoutEffect(() => {
    window.scrollTo(0, 0);
  }, []);
}

/** Estado «Sem conexão» com botão «Tentar novamente», compartilhado por todas as telas de estoque no celular. */
export function EstadoSemConexao({ aoTentar }: { aoTentar: () => void }) {
  return (
    <div className="est-filtros">
      <SemConexao />
      <Button className="cel-bt largo" onClick={aoTentar}>
        Tentar novamente
      </Button>
    </div>
  );
}

/** Seção reutilizável de período dentro de uma `FolhaDeFiltros`. */
export function FiltroPeriodoCelular({ valor, aoMudar }: { valor: Periodo; aoMudar: (p: Periodo) => void }) {
  const idDe = useId();
  const idAte = useId();
  const atalhos = atalhosDePeriodo(false);
  const ativo = atalhos.find((a) => a.p().rotulo === valor.rotulo)?.l ?? "Personalizado";
  const [personalizado, setPersonalizado] = useState(ativo === "Personalizado");

  return (
    <div className="est-grupo">
      <span className="est-rotulo">Período</span>
      <Pilulas
        rotulo="Período"
        valor={personalizado ? "Personalizado" : ativo}
        opcoes={[...atalhos.map((a) => ({ valor: a.l, rotulo: a.l })), { valor: "Personalizado", rotulo: "Personalizado" }]}
        aoEscolher={(v) => {
          if (v === "Personalizado") {
            setPersonalizado(true);
            return;
          }
          setPersonalizado(false);
          const a = atalhos.find((x) => x.l === v);
          if (a) aoMudar(a.p());
        }}
      />
      {personalizado && (
        <div className="est-par">
          <div className="est-campo">
            <label htmlFor={idDe}>De</label>
            <input
              id={idDe}
              type="date"
              value={valor.de}
              onChange={(e) => {
                const de = e.target.value;
                const ate = valor.ate || de;
                aoMudar({ de, ate, rotulo: de && ate ? `${dataBRd(de)} a ${dataBRd(ate)}` : "Personalizado" });
              }}
            />
          </div>
          <div className="est-campo">
            <label htmlFor={idAte}>Até</label>
            <input
              id={idAte}
              type="date"
              value={valor.ate}
              onChange={(e) => {
                const ate = e.target.value;
                const de = valor.de || ate;
                aoMudar({ de, ate, rotulo: de && ate ? `${dataBRd(de)} a ${dataBRd(ate)}` : "Personalizado" });
              }}
            />
          </div>
        </div>
      )}
    </div>
  );
}

/** Folha para selecionar uma loja (origem, destino ou filtro). */
export function FolhaSelecionarLoja({
  aberta,
  titulo,
  lojas,
  selecionada,
  desabilitada,
  aoFechar,
  aoEscolher,
}: {
  aberta: boolean;
  titulo: string;
  lojas: readonly { id: string; nome: string }[];
  selecionada: string;
  desabilitada?: string;
  aoFechar: () => void;
  aoEscolher: (id: string) => void;
}) {
  return (
    <Folha aberta={aberta} titulo={titulo} onFechar={aoFechar}>
      <ul className="cel-acoes" aria-label={titulo}>
        {lojas.map((l) => {
          const travada = l.id === desabilitada;
          const ativa = l.id === selecionada;
          return (
            <li key={l.id}>
              <button
                type="button"
                disabled={travada}
                aria-current={ativa ? "true" : undefined}
                onClick={() => {
                  aoEscolher(l.id);
                  aoFechar();
                }}
              >
                <span>{l.nome}</span>
                {ativa && <Check aria-hidden="true" />}
              </button>
            </li>
          );
        })}
      </ul>
    </Folha>
  );
}

/** Folha com câmera e campo digitável (`ui/celular/Leitor`) para ler código de barras em qualquer tela do estoque. */
export function FolhaLeitorCodigo({
  aberta,
  titulo = "Ler código de barras",
  aoFechar,
  aoLer,
}: {
  aberta: boolean;
  titulo?: string;
  aoFechar: () => void;
  aoLer: (codigo: string) => void | Promise<void>;
}) {
  const [resultado, setResultado] = useState("");
  return (
    <Folha
      aberta={aberta}
      titulo={titulo}
      onFechar={() => {
        setResultado("");
        aoFechar();
      }}
    >
      {aberta && (
        <Leitor
          compacto
          resultado={resultado}
          aoLer={(codigo) => {
            sinalDeLeitura("ok", true);
            setResultado(`Código lido: ${codigo}`);
            void Promise.resolve(aoLer(codigo)).finally(() => {
              aoFechar();
            });
          }}
        />
      )}
    </Folha>
  );
}

/** Barra de busca (reaproveitando `BuscaItem`: recentes, voz e tolerância a erro) + botão da câmera para ler código de barras. */
export function BuscaProdutoEstoque({
  aoEscolher,
  aoLerCodigo,
  abrirCom,
}: {
  aoEscolher: (s: Sugestao) => void;
  aoLerCodigo: () => void;
  abrirCom?: { texto: string } | null;
}) {
  return (
    <div className="est-busca-prod">
      <div className="est-busca-prod-campo">
        <BuscaItem tipo="produto" onPick={aoEscolher} abrirCom={abrirCom} />
      </div>
      <button type="button" className="cel-topo-bt est-busca-prod-cam" aria-label="Ler código de barras" onClick={aoLerCodigo} data-testid="est-ler-codigo">
        <Barcode aria-hidden="true" />
      </button>
    </div>
  );
}

/**
 * Código lido pela câmera num formulário: só entra o produto do casamento exato do servidor (unidade, embalagem ou código
 * interno), nunca um «parecido». Sem casamento, ou com o código em mais de um produto, avisa e oferece a busca com o texto.
 */
export function useProdutoPorCodigo(adicionar: (id: string) => Promise<void>) {
  const toast = useToast();
  const [abrirCom, setAbrirCom] = useState<{ texto: string } | null>(null);
  const lerCodigo = async (lido: string) => {
    const codigo = extrairCodigo(lido);
    try {
      const achados = await api.call(api.client.GET("/itens/por-codigo", { params: { query: { codigo } } }));
      if (achados.length === 1) return await adicionar(achados[0]!.item_id);
      toast(achados.length ? `O código «${codigo}» está em mais de um produto.` : `Produto não encontrado para o código «${codigo}».`, "erro", {
        rotulo: "Buscar produto",
        aoTocar: () => setAbrirCom({ texto: codigo }),
        duracaoMs: 10_000,
      });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível consultar o código agora."), "erro");
    }
  };
  return { lerCodigo, abrirCom };
}
