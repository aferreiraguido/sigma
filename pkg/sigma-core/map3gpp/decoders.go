package map3gpp

import (
	"github.com/org/sigma/pkg/sigma-core/asn1"
)

// ============================================================
// USSD Decoders
// ============================================================

func decodeUSSDArg(elem *asn1.Element) (interface{}, error) {
	arg := &USSDArg{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0: // DataCodingScheme
			if len(child.Value) > 0 {
				arg.DataCodingScheme = child.Value[0]
			}
		case 1: // USSDString
			arg.USSDString = child.Value
		}
	}
	return arg, nil
}

func decodeUSSDRes(elem *asn1.Element) (interface{}, error) {
	res := &USSDRes{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			if len(child.Value) > 0 {
				res.DataCodingScheme = child.Value[0]
			}
		case 1:
			res.USSDString = child.Value
		}
	}
	return res, nil
}

// ============================================================
// SMS Decoders
// ============================================================

func decodeSRIForSMArg(elem *asn1.Element) (interface{}, error) {
	arg := &SRIForSMArg{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			arg.MSISDN = child.Value
		case 1:
			arg.ServiceCentreAddr = child.Value
		case 2:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.SMRPPRI = int(val)
		case 3:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.AlertReason = int(val)
		}
	}
	return arg, nil
}

func decodeSRIForSMRes(elem *asn1.Element) (interface{}, error) {
	res := &SRIForSMRes{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			res.IMSI = child.Value
		case 1:
			res.MSCNumber = child.Value
		case 2:
			res.LMSI = child.Value
		case 3:
			res.SMSSupport = len(child.Value) > 0 && child.Value[0] != 0
		}
	}
	return res, nil
}

func decodeMTForwardSMArg(elem *asn1.Element) (interface{}, error) {
	arg := &MTForwardSMArg{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			arg.IMSI = child.Value
		case 1:
			arg.TPDU = child.Value
		case 2:
			arg.MoreMessagesToSend = len(child.Value) > 0 && child.Value[0] != 0
		case 3:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.AlertReason = int(val)
		}
	}
	return arg, nil
}

func decodeMTForwardSMRes(elem *asn1.Element) (interface{}, error) {
	return &MTForwardSMRes{}, nil
}

func decodeMOForwardSMArg(elem *asn1.Element) (interface{}, error) {
	arg := &MOForwardSMArg{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			arg.TPDU = child.Value
		case 1:
			arg.ServiceCentreAddr = child.Value
		}
	}
	return arg, nil
}

func decodeMOForwardSMRes(elem *asn1.Element) (interface{}, error) {
	res := &MOForwardSMRes{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			res.RPACK = child.Value
		case 1:
			res.RPDU = child.Value
		}
	}
	return res, nil
}

func decodeReportSMDeliveryStatusArg(elem *asn1.Element) (interface{}, error) {
	arg := &ReportSMDeliveryStatusArg{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			arg.IMSI = child.Value
		case 1:
			arg.ServiceCentreAddr = child.Value
		case 2:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.DeliveryOutcome = int(val)
		case 3:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.FailureCause = int(val)
		case 4:
			arg.MoreMessagesToSend = len(child.Value) > 0 && child.Value[0] != 0
		}
	}
	return arg, nil
}

func decodeReportSMDeliveryStatusRes(elem *asn1.Element) (interface{}, error) {
	return &ReportSMDeliveryStatusRes{}, nil
}

// ============================================================
// HLR Decoders
// ============================================================

func decodeInsertSubscriberDataArg(elem *asn1.Element) (interface{}, error) {
	arg := &InsertSubscriberDataArg{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			arg.IMSI = child.Value
		case 1:
			arg.MSISDN = child.Value
		case 2:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.Category = int(val)
		case 3:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.SubscriberStatus = int(val)
		case 4:
			arg.RegionalSubscription = child.Value
		case 5:
			arg.CAMELSubscriptionInfo = child.Value
		case 6:
			arg.ODB = child.Value
		case 7:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.SupportedCAMELPhases = int(val)
		case 8:
			arg.VLRSupervision = len(child.Value) > 0 && child.Value[0] != 0
		case 9:
			arg.LSAInformation = child.Value
		case 10:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.ISTAlertTimer = int(val)
		}
	}
	return arg, nil
}

func decodeDeleteSubscriberDataArg(elem *asn1.Element) (interface{}, error) {
	arg := &DeleteSubscriberDataArg{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			arg.IMSI = child.Value
		case 1:
			arg.VLRNumber = child.Value
		case 2:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.CancellationType = int(val)
		}
	}
	return arg, nil
}

func decodeProvideRoamingNumberArg(elem *asn1.Element) (interface{}, error) {
	arg := &ProvideRoamingNumberArg{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			arg.MSISDN = child.Value
		case 1:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.RequestedNumberType = int(val)
		case 2:
			arg.LMSI = child.Value
		}
	}
	return arg, nil
}

func decodeProvideRoamingNumberRes(elem *asn1.Element) (interface{}, error) {
	res := &ProvideRoamingNumberRes{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			res.RoamingNumber = child.Value
		case 1:
			res.LMSI = child.Value
		}
	}
	return res, nil
}

func decodeSendAuthenticationInfoArg(elem *asn1.Element) (interface{}, error) {
	arg := &SendAuthenticationInfoArg{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			arg.IMSI = child.Value
		case 1:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.AuthenticationSetList = append(arg.AuthenticationSetList, int(val))
		case 2:
			arg.ResyncInfo = child.Value
		}
	}
	return arg, nil
}

func decodeSendAuthenticationInfoRes(elem *asn1.Element) (interface{}, error) {
	res := &SendAuthenticationInfoRes{}
	for _, child := range elem.Children {
		if child.Tag.Number == 0 {
			for _, ai := range child.Children {
				info := &AuthenticationInfo{}
				for _, field := range ai.Children {
					switch field.Tag.Number {
					case 0:
						info.EUTRANVector = decodeEUTRANVector(field)
					case 1:
						info.UTRANVector = decodeUTRANVector(field)
					case 2:
						info.GERANVector = decodeGERANVector(field)
					}
				}
				res.AuthenticationInfoList = append(res.AuthenticationInfoList, *info)
			}
		}
	}
	return res, nil
}

func decodeUpdateLocationArg(elem *asn1.Element) (interface{}, error) {
	arg := &UpdateLocationArg{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			arg.IMSI = child.Value
		case 1:
			arg.MSISDN = child.Value
		case 2:
			arg.LMSI = child.Value
		case 3:
			arg.CellGlobalID = child.Value
		case 4:
			arg.LocationAreaID = child.Value
		case 5:
			arg.VLRNumber = child.Value
		case 6:
			arg.MSCNumber = child.Value
		case 7:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.SupportedCAMELPhases = int(val)
		case 8:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.ISTAlertTimer = int(val)
		case 9:
			arg.IMEI = child.Value
		case 10:
			arg.IMEISV = child.Value
		}
	}
	return arg, nil
}

func decodeUpdateLocationRes(elem *asn1.Element) (interface{}, error) {
	return decodeInsertSubscriberDataArg(elem)
}

func decodeCancelLocationArg(elem *asn1.Element) (interface{}, error) {
	arg := &CancelLocationArg{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			arg.IMSI = child.Value
		case 1:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.CancellationType = int(val)
		}
	}
	return arg, nil
}

func decodePurgeMSArg(elem *asn1.Element) (interface{}, error) {
	arg := &PurgeMSArg{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			arg.IMSI = child.Value
		case 1:
			arg.VLR = child.Value
		}
	}
	return arg, nil
}

func decodeAnyTimeInterrogationArg(elem *asn1.Element) (interface{}, error) {
	arg := &AnyTimeInterrogationArg{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			arg.IMSI = child.Value
		case 1:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.RequestedInfo = int(val)
		}
	}
	return arg, nil
}

func decodeAnyTimeInterrogationRes(elem *asn1.Element) (interface{}, error) {
	res := &AnyTimeInterrogationRes{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			val, _ := asn1.DecodeInteger(child.Value)
			res.SubscriberStatus = int(val)
		case 1:
			res.CurrentLocation = child.Value
		case 2:
			res.IMSI = child.Value
		case 3:
			res.MSISDN = child.Value
		case 4:
			res.RoamingRestricted = len(child.Value) > 0 && child.Value[0] != 0
		}
	}
	return res, nil
}

// ============================================================
// EIR Decoders
// ============================================================

func decodeCheckIMEIArg(elem *asn1.Element) (interface{}, error) {
	arg := &CheckIMEIArg{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			arg.IMEI = child.Value
		case 1:
			val, _ := asn1.DecodeInteger(child.Value)
			arg.EquipmentStatus = int(val)
		}
	}
	return arg, nil
}

func decodeCheckIMEIRes(elem *asn1.Element) (interface{}, error) {
	res := &CheckIMEIRes{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			val, _ := asn1.DecodeInteger(child.Value)
			res.EquipmentStatus = int(val)
		case 1:
			res.IMEI = child.Value
		}
	}
	return res, nil
}

// ============================================================
// Authentication Vector Decoders
// ============================================================

func decodeEUTRANVector(elem *asn1.Element) *EUTRANVector {
	v := &EUTRANVector{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			v.RAND = child.Value
		case 1:
			v.XRES = child.Value
		case 2:
			v.AUTN = child.Value
		case 3:
			v.KASME = child.Value
		}
	}
	return v
}

func decodeUTRANVector(elem *asn1.Element) *UTRANVector {
	v := &UTRANVector{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			v.RAND = child.Value
		case 1:
			v.XRES = child.Value
		case 2:
			v.AUTN = child.Value
		case 3:
			v.CK = child.Value
		case 4:
			v.IK = child.Value
		}
	}
	return v
}

func decodeGERANVector(elem *asn1.Element) *GERANVector {
	v := &GERANVector{}
	for _, child := range elem.Children {
		switch child.Tag.Number {
		case 0:
			v.RAND = child.Value
		case 1:
			v.SRES = child.Value
		case 2:
			v.Kc = child.Value
		}
	}
	return v
}
