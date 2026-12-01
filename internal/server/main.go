package server

import (
	"fmt"
	"io"
	"log"
	"net"

	"github.com/ABUDIYAAAA/ferro/internal/config"
)

func StartServer(config *config.Config) {
	lstnr, err := net.Listen("tcp", fmt.Sprintf("%v:%v", config.Host, config.Port))

	if err != nil {
		log.Panicln("Error starting server: ", err)
	}

	defer lstnr.Close()

	for {
		conn, err := lstnr.Accept()

		if err != nil {
			log.Println("Error accepting conn: ", err)
		}
		log.Println("New connection: ", conn.RemoteAddr())
		go handleConn(conn)
	}

}

func handleConn(conn net.Conn) {
	for {
		var buf = make([]byte, 512)
		n, err := conn.Read(buf[:])
		if err != nil {
			conn.Close()
			if err == io.EOF {
				log.Println("Client disconnected")
				break
			}

			log.Println("Error reading command: ", err)
			break
		}

		cmd := string(buf[:n])

		log.Print("Recieved command: ", cmd)
	}
}
