package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"time"
)

const requestTimeout = 4 * time.Second

var activeRequests = make(chan struct{}, 32)

func serveUDP(listener net.PacketConn, upstream string) {
	defer listener.Close()
	buffer := make([]byte, 65535)
	for {
		length, source, err := listener.ReadFrom(buffer)
		if err != nil {
			log.Printf("DNS UDP listener stopped: %v", err)
			return
		}
		select {
		case activeRequests <- struct{}{}:
		default:
			continue
		}
		go func(query []byte, source net.Addr) {
			defer func() { <-activeRequests }()
			peer, err := net.DialTimeout("udp", upstream, requestTimeout)
			if err != nil {
				return
			}
			defer peer.Close()
			if err := peer.SetDeadline(time.Now().Add(requestTimeout)); err != nil {
				return
			}
			if _, err := peer.Write(query); err != nil {
				return
			}
			reply := make([]byte, 65535)
			if n, err := peer.Read(reply); err == nil {
				_, _ = listener.WriteTo(reply[:n], source)
			}
		}(append([]byte(nil), buffer[:length]...), source)
	}
}

func serveTCP(listener net.Listener, upstream string) {
	defer listener.Close()
	for {
		client, err := listener.Accept()
		if err != nil {
			log.Printf("DNS TCP listener stopped: %v", err)
			return
		}
		select {
		case activeRequests <- struct{}{}:
		default:
			_ = client.Close()
			continue
		}
		go func() {
			defer func() { <-activeRequests }()
			defer client.Close()
			peer, err := net.DialTimeout("tcp", upstream, requestTimeout)
			if err != nil {
				return
			}
			defer peer.Close()
			deadline := time.Now().Add(requestTimeout)
			if client.SetDeadline(deadline) != nil || peer.SetDeadline(deadline) != nil {
				return
			}
			done := make(chan struct{})
			go func() {
				_, _ = io.Copy(peer, client)
				close(done)
			}()
			_, _ = io.Copy(client, peer)
			_ = client.Close()
			<-done
		}()
	}
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("provide the Android network's upstream DNS IP")
	}
	upstreamIP, err := netip.ParseAddr(os.Args[1])
	if err != nil || upstreamIP.IsLoopback() || upstreamIP.IsUnspecified() || upstreamIP.IsMulticast() {
		log.Fatal("upstream must be a non-loopback unicast IP address")
	}
	upstream := netip.AddrPortFrom(upstreamIP, 53).String()
	listeners := 0
	for _, host := range []string{"127.0.0.1", "::1"} {
		address := net.JoinHostPort(host, "53")
		if listener, err := net.ListenPacket("udp", address); err != nil {
			log.Printf("Could not bind UDP %s: %v", address, err)
		} else {
			listeners++
			go serveUDP(listener, upstream)
		}
		if listener, err := net.Listen("tcp", address); err != nil {
			log.Printf("Could not bind TCP %s: %v", address, err)
		} else {
			go serveTCP(listener, upstream)
		}
	}
	if listeners == 0 {
		log.Fatal("could not open any loopback UDP DNS listener")
	}
	fmt.Println("Loopback DNS is ready")
	select {}
}
