import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import ts from 'typescript';
import { DEVICE_ACTION_GROUPS, UNAVAILABLE_ACTION_COUNT } from './components/device-actions.ts';

function source(relative: string) {
  const url = new URL(relative, import.meta.url);
  return ts.createSourceFile(url.pathname, readFileSync(url, 'utf8'), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
}

function findAll<T extends ts.Node>(root: ts.Node, predicate: (node: ts.Node) => node is T): T[];
function findAll(root: ts.Node, predicate: (node: ts.Node) => boolean): ts.Node[];
function findAll(root: ts.Node, predicate: (node: ts.Node) => boolean): ts.Node[] {
  const result: ts.Node[] = [];
  const visit = (node: ts.Node) => { if (predicate(node)) result.push(node); ts.forEachChild(node, visit); };
  visit(root);
  return result;
}

type Jsx = ts.JsxElement | ts.JsxSelfClosingElement;
function isJsx(node: ts.Node): node is Jsx { return ts.isJsxElement(node) || ts.isJsxSelfClosingElement(node); }
function opening(node: Jsx) { return ts.isJsxElement(node) ? node.openingElement : node; }
function tag(node: Jsx) { return opening(node).tagName.getText(); }
function attribute(node: Jsx, name: string) {
  return opening(node).attributes.properties.find((item): item is ts.JsxAttribute =>
    ts.isJsxAttribute(item) && item.name.getText() === name);
}
function hasClass(node: Jsx, name: string) {
  const initializer = attribute(node, 'className')?.initializer;
  return !!initializer && findAll(initializer, ts.isStringLiteral).some(item => item.text.split(/\s+/).includes(name));
}
function one<T>(items: T[], label: string): T { assert.equal(items.length, 1, label); return items[0]; }
function ancestor(node: ts.Node, predicate: (item: ts.Node) => boolean): ts.Node | undefined {
  for (let current = node.parent; current; current = current.parent) if (predicate(current)) return current;
  return undefined;
}
function childIndex(parent: ts.JsxElement, descendant: ts.Node) {
  let child = descendant;
  while (child.parent !== parent) { assert.ok(child.parent, 'Expected JSX descendant'); child = child.parent; }
  return parent.children.indexOf(child as ts.JsxChild);
}
function declaration(root: ts.Node, name: string) {
  return one(findAll(root, ts.isVariableDeclaration).filter(item => ts.isIdentifier(item.name) && item.name.text === name), `Expected ${name} declaration`);
}
function property(object: ts.ObjectLiteralExpression, name: string) {
  return one(object.properties.filter(item => item.name?.getText() === name), `Expected ${name} property`);
}
function calls(root: ts.Node, callee: string) {
  return findAll(root, ts.isCallExpression).filter(item => item.expression.getText() === callee);
}
function containsReference(root: ts.Node, name: string) {
  return findAll(root, node => ts.isPropertyAccessExpression(node) && node.getText() === name).length > 0;
}

test('status chips are actual descendants of the compact header, not a second header sibling', () => {
  const file = source('./components/DeviceControlPage.tsx');
  const status = one(findAll(file, isJsx).filter(node => hasClass(node, 'device-control-statusbar')), 'Expected one status bar');
  const header = ancestor(status, node => isJsx(node) && tag(node) === 'header');
  assert.ok(header && isJsx(header) && hasClass(header, 'device-control-topbar'));
});

test('main preserves support visual then analysis then the collapsed facts or selected tab', () => {
  const file = source('./components/DeviceControlPage.tsx');
  const main = one(findAll(file, ts.isJsxElement).filter(node => hasClass(node, 'device-control-main')), 'Expected one main column');
  const visual = one(findAll(main, isJsx).filter(node => tag(node) === 'DeviceMdmPanel'), 'Expected reused support visual');
  const variant = attribute(visual, 'variant')?.initializer;
  assert.ok(variant && ts.isStringLiteral(variant) && variant.text === 'control-page');
  const analysis = one(findAll(main, isJsx).filter(node => tag(node) === 'section' && hasClass(node, 'device-control-analysis')), 'Expected one analysis card');
  const facts = one(findAll(main, isJsx).filter(node => hasClass(node, 'device-control-facts')), 'Expected native facts details');
  const tabs = one(findAll(main, isJsx).filter(node => hasClass(node, 'device-control-tab-panel')), 'Expected alternate tab card');
  assert.ok(childIndex(main, visual) < childIndex(main, analysis));
  assert.ok(childIndex(main, analysis) < childIndex(main, facts));
  assert.ok(childIndex(main, analysis) < childIndex(main, tabs));
});

test('device facts start collapsed and native details open is controlled by infoExpanded', () => {
  const file = source('./components/DeviceControlPage.tsx');
  const state = one(findAll(file, ts.isVariableDeclaration).filter(node => ts.isArrayBindingPattern(node.name)
    && node.name.elements[0]?.getText() === 'infoExpanded'), 'Expected information expansion state');
  assert.ok(state.initializer && ts.isCallExpression(state.initializer));
  assert.equal(state.initializer.expression.getText(), 'useState');
  assert.equal(state.initializer.arguments[0]?.kind, ts.SyntaxKind.FalseKeyword);
  const details = one(findAll(file, isJsx).filter(node => hasClass(node, 'device-control-facts')), 'Expected facts details');
  assert.equal(tag(details), 'details');
  const open = attribute(details, 'open')?.initializer;
  assert.ok(open && ts.isJsxExpression(open) && open.expression && ts.isIdentifier(open.expression));
  assert.equal(open.expression.text, 'infoExpanded');
  const toggle = attribute(details, 'onToggle')?.initializer;
  assert.ok(toggle && calls(toggle, 'setInfoExpanded').some(call => call.arguments[0]?.getText() === 'event.currentTarget.open'));
});

test('support uses the orb presentation and policy is native details closed by default', () => {
  const file = source('./components/DeviceMdmPanel.tsx');
  const policy = one(findAll(file, isJsx).filter(node => hasClass(node, 'mdm-policy')), 'Expected one policy disclosure');
  assert.equal(tag(policy), 'details');
  assert.equal(attribute(policy, 'open'), undefined);
  assert.ok(findAll(policy, isJsx).some(node => tag(node) === 'summary'));
  assert.ok(findAll(file, isJsx).some(node => tag(node) === 'Button' && hasClass(node, 'mdm-orb')));
  assert.ok(findAll(file, isJsx).some(node => hasClass(node, 'mdm-orb-stage')));
});

test('fourteen unavailable actions remain pure inventory and actual action buttons stay disabled', () => {
  assert.equal(UNAVAILABLE_ACTION_COUNT, 14);
  const actions = DEVICE_ACTION_GROUPS.flatMap(group => [...group.actions]);
  assert.equal(actions.length, 14);
  assert.equal(new Set(actions.map(action => action.id)).size, 14);
  const file = source('./components/DeviceActionSidebar.tsx');
  const button = one(findAll(file, isJsx).filter(node => tag(node) === 'button' && !!attribute(node, 'data-unavailable-action')), 'Expected unavailable action template');
  assert.ok(attribute(button, 'disabled'));
  assert.equal(attribute(button, 'disabled')?.initializer, undefined);
  assert.equal(attribute(button, 'onClick'), undefined);
});

test('independent device bootstrap occurs only after the AuthGate login return', () => {
  const file = source('./App.tsx');
  const gate = one(findAll(file, ts.isFunctionDeclaration).filter(node => node.name?.text === 'AuthGate'), 'Expected AuthGate');
  assert.ok(gate.body);
  const loginGuard = one(gate.body.statements.filter((node): node is ts.IfStatement => ts.isIfStatement(node)
    && ts.isPrefixUnaryExpression(node.expression) && node.expression.operator === ts.SyntaxKind.ExclamationToken
    && ts.isIdentifier(node.expression.operand) && node.expression.operand.text === 'user'), 'Expected unauthenticated early return');
  assert.ok(ts.isReturnStatement(loginGuard.thenStatement), 'The unauthenticated branch must return before route bootstrap');
  assert.ok(findAll(loginGuard.thenStatement, isJsx).some(node => tag(node) === 'LoginPage'));
  const route = one(findAll(gate.body, isJsx).filter(node => tag(node) === 'DevicePageRoute'), 'Expected independent route in AuthGate');
  let routeStatement: ts.Node = route;
  while (routeStatement.parent !== gate.body) { assert.ok(routeStatement.parent); routeStatement = routeStatement.parent; }
  assert.ok(gate.body.statements.indexOf(loginGuard) < gate.body.statements.indexOf(routeStatement as ts.Statement));
  assert.ok(findAll(file, isJsx).some(node => tag(node) === 'AuthProvider' && findAll(node, isJsx).some(child => tag(child) === 'AuthGate')));
});

test('independent host fetch passes its own query AbortSignal and never falls back to demo or placeholder records', () => {
  const file = source('./components/DevicePageRoute.tsx');
  const query = declaration(file, 'query');
  assert.ok(query.initializer && ts.isCallExpression(query.initializer));
  const options = query.initializer.arguments[0];
  assert.ok(options && ts.isObjectLiteralExpression(options));
  const queryFn = property(options, 'queryFn');
  assert.ok(ts.isPropertyAssignment(queryFn) && ts.isArrowFunction(queryFn.initializer));
  assert.ok(ts.isObjectBindingPattern(queryFn.initializer.parameters[0].name));
  assert.ok(queryFn.initializer.parameters[0].name.elements.some(item => item.name.getText() === 'signal'));
  const request = one(calls(queryFn.initializer, 'apiRequest'), 'Expected one authenticated device query');
  assert.ok(request.arguments[0]?.getText().startsWith('`/devices/${encodeURIComponent('));
  const requestOptions = request.arguments[1];
  assert.ok(requestOptions && ts.isObjectLiteralExpression(requestOptions));
  assert.ok(ts.isShorthandPropertyAssignment(property(requestOptions, 'signal')));
  assert.equal(options.properties.some(item => ['initialData', 'placeholderData'].includes(item.name?.getText() || '')), false);
  assert.equal(findAll(file, ts.isIdentifier).some(node => /^DEMO_|fixture|mock/i.test(node.text)), false);
  const page = one(findAll(file, isJsx).filter(node => tag(node) === 'DeviceControlPage'), 'Expected authorized detail page');
  const device = attribute(page, 'device')?.initializer;
  assert.ok(device && ts.isJsxExpression(device) && device.expression?.getText() === 'query.data');
});

test('external edit mutation propagates pending state and cancels or fences detail polling', () => {
  const host = source('./components/DevicePageRoute.tsx');
  const page = one(findAll(host, isJsx).filter(node => tag(node) === 'DeviceControlPage'), 'Expected detail mount');
  const pending = attribute(page, 'externalMutationPending')?.initializer;
  assert.ok(pending && ts.isJsxExpression(pending) && pending.expression?.getText() === 'externalSaving');
  const save = declaration(host, 'save');
  assert.ok(save.initializer && ts.isArrowFunction(save.initializer));
  const requests = calls(save.initializer, 'apiRequest');
  const start = one(calls(save.initializer, 'setExternalSaving').filter(node => node.arguments[0]?.kind === ts.SyntaxKind.TrueKeyword), 'Expected pending before PATCH');
  assert.ok(start.pos < one(requests, 'Expected one edit PATCH').pos);
  const transaction = one(findAll(save.initializer, ts.isTryStatement), 'Expected edit try/finally');
  assert.ok(transaction.finallyBlock && calls(transaction.finallyBlock, 'setExternalSaving').some(node => node.arguments[0]?.kind === ts.SyntaxKind.FalseKeyword));

  const file = source('./components/DeviceControlPage.tsx');
  const ref = declaration(file, 'externalPendingRef');
  assert.ok(ref.initializer && ts.isCallExpression(ref.initializer) && ref.initializer.arguments[0]?.getText() === 'externalMutationPending');
  assert.ok(findAll(file, ts.isBinaryExpression).some(node => node.left.getText() === 'externalPendingRef.current'
    && node.operatorToken.kind === ts.SyntaxKind.EqualsToken && node.right.getText() === 'externalMutationPending'));
  assert.ok(calls(file, 'useEffect').some(effect => {
    const callback = effect.arguments[0];
    const dependencies = effect.arguments[1];
    return !!callback && !!dependencies && ts.isArrayLiteralExpression(dependencies)
      && dependencies.elements.some(item => item.getText() === 'externalMutationPending')
      && findAll(callback, ts.isIfStatement).some(branch => branch.expression.getText() === 'externalMutationPending'
        && calls(branch.thenStatement, 'detailGate.current.cancel').length > 0);
  }));
  const refresh = declaration(file, 'refreshDetail');
  assert.ok(refresh.initializer && ts.isCallExpression(refresh.initializer));
  const callback = refresh.initializer.arguments[0];
  assert.ok(callback && ts.isArrowFunction(callback) && ts.isBlock(callback.body));
  const guard = callback.body.statements[0];
  assert.ok(ts.isIfStatement(guard) && ts.isReturnStatement(guard.thenStatement));
  assert.ok(containsReference(guard.expression, 'savingRef.current') && containsReference(guard.expression, 'externalPendingRef.current'));
  assert.ok(guard.end < one(calls(callback, 'detailGate.current.begin'), 'Expected fenced detail operation').pos);
});
