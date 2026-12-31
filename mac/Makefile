APP = ../bin/Demo/Else.app

.PHONY: demo build
demo: build
	open $(APP)

include Sources.mk

build: check-mac-identity
	mkdir -p $(APP)/Contents/MacOS $(APP)/Contents/Resources
	cp app/Else.icns $(APP)/Contents/Resources/
	sh scripts/build-info.sh $(APP)/Contents/Info.plist
	xcrun swiftc -target "$$(uname -m)-apple-macosx$$(plutil -extract LSMinimumSystemVersion raw app/Info.plist)" \
		-swift-version 6 -D DEMO $(MAC_APP_SOURCES) -module-name ElseBrowser -o $(APP)/Contents/MacOS/Else
	codesign --force --sign "$(MAC_IDENTITY)" $(APP)
