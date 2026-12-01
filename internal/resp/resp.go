package resp

import "errors"

func Decode(data []byte) (any, error) {
	if len(data) == 0 {
		return nil, errors.New("no data")
	}

	result, _, err := decodeOne(data)

	if err != nil {
		return nil, err
	}

	return result, nil
}

func decodeOne(data []byte) (any, int, error) {

	switch data[0] {
	case '+':
		return decodeSimpleString(data)
	case '-':
		return decodeSimpleError(data)
	case ':':
		return decodeSimpleInteger(data)
	case '$':
		return decodeBulkString(data)
	case '*':
		return decodeArray(data)

	}

	return nil, 0, nil

}

func decodeArray(data []byte) (any, int, error) {
	pos := 1

	// reading the length
	count, delta := decodeLength(data[pos:])
	pos += delta

	var elems []interface{} = make([]interface{}, count)
	for i := range elems {
		elem, delta, err := decodeOne(data[pos:])
		if err != nil {
			return nil, 0, err
		}
		elems[i] = elem
		pos += delta
	}
	return elems, pos, nil
}
func decodeLength(data []byte) (int, int) {
	pos, length := 0, 0
	for pos = range data {
		b := data[pos]
		if !(b >= '0' && b <= '9') {
			return length, pos + 2
		}
		length = length*10 + int(b-'0')
	}
	return 0, 0
}

func decodeBulkString(data []byte) (string, int, error) {
	pos := 1

	len, delta := decodeLength(data[pos:])
	pos += delta

	return string(data[pos:(pos + len)]), pos + len + 2, nil

}

func decodeSimpleInteger(data []byte) (int64, int, error) {
	pos := 1
	negative := false

	if data[pos] == '-' {
		negative = true
		pos += 1
	}

	if data[pos] == '+' {
		negative = false
		pos += 1
	}

	var number int64 = 0

	for ; data[pos] != '\r'; pos++ {
		number *= 10
		number += int64(data[pos] - '0')
	}

	if negative {
		number *= -1
	}

	return number, pos + 2, nil
}

func decodeSimpleError(data []byte) (string, int, error) {
	pos := 1

	for ; data[pos] != '\r'; pos++ {

	}

	return string(data[1:pos]), pos + 2, nil
}

func decodeSimpleString(data []byte) (string, int, error) {
	pos := 1

	for ; data[pos] != '\r'; pos++ {

	}

	return string(data[1:pos]), pos + 2, nil
}
