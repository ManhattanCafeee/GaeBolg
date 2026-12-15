// Package client
package client

import (
	"io"

	"resty.dev/v3"
)

var client = resty.New()

func DownloadFile(url string) (io.ReadCloser, error) {
	resp, err := client.R().Get(url)
	return resp.Body, err
}
