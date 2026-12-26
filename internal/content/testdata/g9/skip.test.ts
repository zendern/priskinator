it.skip("fires", () => {});
describe.skip("fires", () => {});
xit("fires", () => {});
test("does not fire", () => {
  const s = "it.skip( inside a string";
  expect(s).toBeTruthy();
});
