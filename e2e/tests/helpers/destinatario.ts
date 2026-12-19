// Destinatário fiscal fictício dos E2E de NF-e (TEST-84): o CNPJ de teste e o endereço da Avenida Paulista (nada de dados reais, regra 10).
// Antes, o mesmo objeto estava escrito em 10 specs (5 deles como `const destino = (nome) => ({ … })`).

/** CNPJ fictício (dígitos válidos) do destinatário de teste. */
export const CNPJ_DESTINATARIO = "11444777000161";

/** Endereço padrão do destinatário de teste (São Paulo, Avenida Paulista). */
export const enderecoDestinatario = {
  cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "São Paulo", codigo_municipio: "3550308", uf: "SP",
};

/**
 * `destinatario` de `POST /fiscal/nfe`: contribuinte de IE `111222333` com o `nome` dado. O `documento` e o `endereco` têm padrão;
 * quem precisa de outro CNPJ ou de um endereço próprio (p. ex. o de `enderecoFiscal`, da loja) os passa.
 */
export function destinatarioFiscal(nome: string, documento = CNPJ_DESTINATARIO, endereco: Record<string, string> = enderecoDestinatario) {
  return { documento, nome, indicador_ie: 1, ie: "111222333", ...endereco };
}
