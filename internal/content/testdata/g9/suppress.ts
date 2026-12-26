// eslint-disable-next-line no-console
console.log("a");
// @ts-expect-error
const n: number = "a";
/* istanbul ignore next */
const s = "// @ts-ignore inside a string does not fire";
// a comment about eslint config does not fire: no directive here
