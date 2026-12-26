// DUP-190: o corpo do menu «Fornecedor» dos filtros (busca, nome + documento e «Limpar») e o chip que o abre.
// Estava escrito igual no `ChipFiltro` de Movimentações, Itens e Cotações e no `Popover` do Reajuste de preços.
//  - `FornecedorFiltro`: o chip «Fornecedor: nome» (por cima do `ChipFiltro`).
//  - `FornecedorBusca`: só o corpo, para quem tem outro botão (o «Escolher fornecedor» do Reajuste).
// `detalhe="nenhum"` mostra só o nome (Cotações); o padrão acrescenta o documento formatado.
import { X } from "@phosphor-icons/react";
import { buscarFornecedores, type FornecedorBusca as Fornecedor } from "../lib/listas-apoio";
import { BuscaCampo } from "./BuscaCampo";
import { ChipFiltro } from "./ChipFiltro";

type Corpo = {
  /** Id do fornecedor escolhido; com ele aparece o «Limpar». */
  valor?: string;
  aoEscolher: (f: Fornecedor) => void;
  aoLimpar: () => void;
  /** Fecha o menu depois de escolher ou limpar. */
  aoFechar: () => void;
  placeholder?: string;
  detalhe?: "documento" | "nenhum";
};

export function FornecedorBusca({ valor, aoEscolher, aoLimpar, aoFechar, placeholder = "Nome ou CNPJ do fornecedor", detalhe = "documento" }: Corpo) {
  return (
    <div style={{ padding: 6, width: 280 }}>
      <BuscaCampo
        label="Buscar fornecedor"
        placeholder={placeholder}
        buscar={buscarFornecedores}
        render={(p) =>
          detalhe === "nenhum" ? (
            p.nome
          ) : (
            <>
              {p.nome}
              <small>{p.documento_formatado}</small>
            </>
          )
        }
        onPick={(p) => (aoEscolher(p), aoFechar())}
      />
      {valor && (
        <button className="it" onClick={() => (aoLimpar(), aoFechar())}>
          <X className="ic" />
          Limpar
        </button>
      )}
    </div>
  );
}

export function FornecedorFiltro({ nome, ...corpo }: Omit<Corpo, "aoFechar"> & { nome?: string }) {
  return (
    <ChipFiltro rotulo="Fornecedor" ativo={!!corpo.valor} texto={nome}>
      {(fechar) => <FornecedorBusca {...corpo} aoFechar={fechar} />}
    </ChipFiltro>
  );
}
