/** O cumprimento do alto do Painel e do Início do celular, pela hora do aparelho. */
export const saudacao = () => {
  const h = new Date().getHours();
  return h < 12 ? "Bom dia" : h < 18 ? "Boa tarde" : "Boa noite";
};
