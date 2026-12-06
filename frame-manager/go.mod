module openaquaphotos/frame-manager

go 1.26.0

require (
	github.com/disintegration/imaging v1.6.2
	golang.org/x/image v0.42.0
)

require (
	github.com/eclipse/paho.mqtt.golang v1.5.1
	openaquaphotos/framestats v0.0.0
)

require (
	github.com/gorilla/websocket v1.5.3 // indirect
	golang.org/x/net v0.44.0 // indirect
	golang.org/x/sync v0.17.0 // indirect
)

replace openaquaphotos/framestats => ../framestats
