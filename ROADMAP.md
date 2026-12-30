# Else Browser roadmap

These are proposed priorities for development. The order is open for discussion.

## Rendering

- Improve line breaking in languages such as Thai, where spaces do not reliably mark word boundaries. Check wrapping with fallback fonts.
- Keep text, images and form controls in the right positions when a web font loads or the window changes size.

## Interactive pages

- Check that scripts see the correct viewport size on first load and after resizing.
- Test keyboard navigation, text selection and editing in forms. Check the values and events that page scripts receive.
- Preserve scroll position and form state when navigating back and forward in the macOS app.

## Regression testing

- Extend the Web Platform Tests run on pull requests beyond CSS Nesting and CSS Variables. Start with a reproducible set of text layout tests.
- Reduce bugs found on real pages to small, public test cases that run offline.

## Platform plans

- [Linux](docs/roadmap/linux.md) covers testing the CLI and building a desktop browser.
- [iOS](docs/roadmap/ios.md) outlines a UIKit app with isolated browser processes.

To work on an item, pick one observable behaviour and a test that demonstrates it. The [contribution guide](CONTRIBUTING.md) walks through a Thai line-breaking example.
